package application

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/config"
	platformredis "mfncanvas/internal/platform/redis"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/shared/protocol"
	"mfncanvas/internal/testutil/testdb"
)

// TestRecordLogicalRouteUpstreamFailureWithKeyDetachesCanceledContext 验证传入已取消的 ctx 时，
// RecordLogicalRouteUpstreamFailureWithKey 仍能可靠将失效 API Key 置为 auto_disabled 并写入 Redis 熔断键。
func TestRecordLogicalRouteUpstreamFailureWithKeyDetachesCanceledContext(t *testing.T) {
	db := testdb.OpenTestDB(t)
	mr := miniredis.RunT(t)
	origCfg := config.Cfg
	t.Cleanup(func() { config.Cfg = origCfg })
	config.Cfg.RedisAddr = mr.Addr()
	config.Cfg.RedisPassword = ""
	config.Cfg.RedisDB = 0
	config.Cfg.RedisTLS = false
	config.Cfg.RedisPrefix = "test-t21-app"

	mgr := platformredis.NewManager()
	t.Cleanup(func() { _ = mgr.Close() })

	holder := channelssvc.NewRoutePolicyHolder(mgr)
	policy := channelssvc.DefaultRoutePolicy()
	policy.AutoDisableInvalidKey = true
	holder.SetPolicy(policy)
	breaker := channelssvc.NewRouteCircuitBreakerWithPolicy(mgr, holder)

	svc := mustNewTestService(t, db, Deps{
		PolicyHolder:   holder,
		CircuitBreaker: breaker,
	})

	admin := Actor{ID: "admin-t21", Role: "admin"}
	created, err := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name:      "多Key熔断渠道",
		APIFormat: "openai",
		BaseURL:   "https://api.example.com/v1",
		APIKeys:   []string{"sk-bad-key-111111", "sk-good-key-222222"},
	})
	if err != nil {
		t.Fatalf("AdminCreateChannel failed: %v", err)
	}
	keys, err := channelsrepository.NewStore(db).ListChannelAPIKeys(created.ID, false)
	if err != nil || len(keys) != 2 {
		t.Fatalf("ListChannelAPIKeys = (%d, %v)", len(keys), err)
	}
	badKeyID := keys[0].ID

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	svc.RecordLogicalRouteUpstreamFailureWithKey(canceledCtx, created.ID, "cm-1", badKeyID, 401, "invalid api key", 0)

	reloadedKeys, err := channelsrepository.NewStore(db).ListChannelAPIKeys(created.ID, false)
	if err != nil {
		t.Fatalf("reload keys failed: %v", err)
	}
	var badKey *channelsdto.ChannelAPIKey
	for i := range reloadedKeys {
		if reloadedKeys[i].ID == badKeyID {
			badKey = &reloadedKeys[i]
			break
		}
	}
	if badKey == nil || badKey.Status != channelsdto.ChannelKeyStatusAutoDisabled {
		t.Fatalf("expected bad key auto_disabled despite canceled ctx, got %+v", badKey)
	}
	if !breaker.IsKeyBlocked(context.Background(), badKeyID) {
		t.Fatalf("expected bad key blocked in breaker/redis despite canceled ctx")
	}
}

// TestPublicLogicalModelProjectsWorkflowProtocolAndSanitizedFields 验证逻辑模型绑定工作流协议渠道模型时：
//   - PublicLogicalModel 投影 protocol: "workflow" 与启用字段；
//   - 禁用字段（enabled: false）被过滤；
//   - 响应 JSON 绝对不含 workflowJson 与 workflowGraph；
//   - 非工作流逻辑模型不投影 protocol / workflow。
func TestPublicLogicalModelProjectsWorkflowProtocolAndSanitizedFields(t *testing.T) {
	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	svc := mustNewTestService(t, db, Deps{
		ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		GroupPricing: func(_ *gorm.DB, _, _, _ string) (GroupPricing, error) {
			return GroupPricing{RateMicrocredits: 1_000_000, MultiplierBPS: 10000}, nil
		},
	})
	admin := Actor{ID: "admin-t22", Role: "admin"}
	ch, err := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name:      "ComfyUI 工作流渠道",
		APIFormat: "openai",
		BaseURL:   "https://comfy.example.com",
		APIKey:    "sk-comfy-123456",
	})
	if err != nil {
		t.Fatalf("AdminCreateChannel failed: %v", err)
	}
	wfCap := json.RawMessage(`{
		"version": 1,
		"workflow": {
			"kind": "workflow",
			"fields": [
				{"nodeId": "10", "fieldName": "text", "label": "提示词", "source": "prompt", "required": true},
				{"nodeId": "11", "fieldName": "steps", "label": "步数", "fieldType": "INT", "min": 1, "max": 50, "step": 1, "default": 20, "enabled": true},
				{"nodeId": "12", "fieldName": "internal_secret", "label": "内部参数", "enabled": false}
			],
			"workflowJson": {
				"10": {"class_type": "CLIPTextEncode", "inputs": {"text": "top-secret-graph"}}
			},
			"workflowGraph": {
				"nodes": [{"id": 10, "type": "CLIPTextEncode"}]
			}
		}
	}`)
	cm, err := svc.AdminCreateChannelModel(admin, ch.ID, channelssvc.AdminChannelModelSaveInput{
		ModelKey:         "comfy-flux-wf",
		DisplayName:      "Flux 演示工作流",
		Capability:       "image",
		Protocol:         string(channelsdto.ChannelInterfaceComfyUIImage),
		Enabled:          true,
		PriceCurrency:    "credits",
		BillingMode:      "fixed_request",
		CapabilityConfig: wfCap,
		PriceTiers: []channelssvc.AdminChannelModelPriceTierInput{
			{
				Name:                  "默认价",
				Selector:              map[string]string{},
				BillingMode:           "fixed_request",
				UnitPriceMicrocredits: 2_000_000,
				CostPricing: &pricevalue.CreditCostPricing{
					Configured:            true,
					UnitPriceMicrocredits: 1_000_000,
				},
				Enabled:         true,
				PriceConfigured: true,
			},
		},
	})
	if err != nil {
		t.Fatalf("AdminCreateChannelModel failed: %v", err)
	}

	_, err = svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code:                 "flux-wf-logical",
		Name:                 "Flux 工作流前台模型",
		Capability:           "image",
		Enabled:              true,
		PricePolicy:          "channel",
		SourceChannelModelID: cm.ID,
		CapabilitySpec:       channelssvc.CapabilitySpec{Version: 1, Capability: "image"},
		DefaultOptions:       map[string]any{},
		Routes: []channelssvc.LogicalRouteRequest{
			{ChannelModelID: cm.ID, Enabled: true, Priority: 100, Weight: 100},
		},
	})
	if err != nil {
		t.Fatalf("SaveAdminLogicalModel failed: %v", err)
	}

	models, err := svc.PublicLogicalModels(UserGroupAccess{
		UserID:      "user-1",
		GroupCode:   "default",
		AllChannels: true,
	}, nil)
	if err != nil {
		t.Fatalf("PublicLogicalModels failed: %v", err)
	}
	if len(models) != 1 {
		t.Fatalf("expected 1 public logical model, got %d", len(models))
	}
	got := models[0]
	if got.Protocol != "workflow" {
		t.Fatalf("PublicLogicalModel.Protocol = %q, want \"workflow\"", got.Protocol)
	}
	if got.Workflow == nil {
		t.Fatal("expected PublicLogicalModel.Workflow non-nil")
	}
	if got.Workflow.Kind != "workflow" {
		t.Fatalf("PublicLogicalModel.Workflow.Kind = %q, want \"workflow\"", got.Workflow.Kind)
	}
	if len(got.Workflow.Fields) != 2 {
		t.Fatalf("expected 2 enabled fields, got %d (%+v)", len(got.Workflow.Fields), got.Workflow.Fields)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal PublicLogicalModel failed: %v", err)
	}
	jsonText := string(encoded)
	if strings.Contains(jsonText, "workflowJson") || strings.Contains(jsonText, "workflowGraph") || strings.Contains(jsonText, "top-secret-graph") {
		t.Fatalf("PublicLogicalModel JSON leaked sensitive workflow topology: %s", jsonText)
	}
	if strings.Contains(jsonText, "internal_secret") {
		t.Fatalf("PublicLogicalModel JSON leaked disabled field: %s", jsonText)
	}
}

// TestAdminUpdateChannelExplicitAPIKeyUpdateModeAndPolicyReload 验证：
// 1. AdminUpdateChannel 支持显式 apiKeyUpdateMode（append / replace），改 baseUrl 拒绝 append；
// 2. RoutePolicyHolder.TouchMonitorTimestamp 从数据库重读刷新快照，绝不用旧内存快照覆盖并发已提交的策略变更。
func TestAdminUpdateChannelExplicitAPIKeyUpdateModeAndPolicyReload(t *testing.T) {
	db := testdb.OpenTestDB(t)
	svc := mustNewTestService(t, db, Deps{})
	admin := Actor{ID: "admin-t24", Role: "admin"}

	ch, err := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name:      "显式多Key模式渠道",
		APIFormat: "openai",
		BaseURL:   "https://api.example.com/v1",
		APIKey:    "sk-initial-key-111111",
	})
	if err != nil {
		t.Fatalf("AdminCreateChannel failed: %v", err)
	}

	// 单 Key 池显式 append 应追加为 2 把 Key（不再隐式覆盖）。
	appended, err := svc.AdminUpdateChannel(admin, ch.ID, channelssvc.AdminChannelUpdateInput{
		ExpectedUpdatedAt: ch.UpdatedAt,
		APIKeys:           []string{"sk-second-key-222222"},
		APIKeyUpdateMode:  channelssvc.ChannelAPIKeyUpdateModeAppend,
	})
	if err != nil {
		t.Fatalf("AdminUpdateChannel append failed: %v", err)
	}
	if appended.KeyPool == nil || appended.KeyPool.TotalKeys != 2 {
		t.Fatalf("expected 2 keys after explicit append, got %+v", appended.KeyPool)
	}

	// 多 Key 池显式 replace 应整池替换为 1 把新 Key。
	replaced, err := svc.AdminUpdateChannel(admin, ch.ID, channelssvc.AdminChannelUpdateInput{
		ExpectedUpdatedAt: appended.UpdatedAt,
		APIKeys:           []string{"sk-only-key-333333"},
		APIKeyUpdateMode:  channelssvc.ChannelAPIKeyUpdateModeReplace,
	})
	if err != nil {
		t.Fatalf("AdminUpdateChannel replace failed: %v", err)
	}
	if replaced.KeyPool == nil || replaced.KeyPool.TotalKeys != 1 {
		t.Fatalf("expected 1 key after explicit replace, got %+v", replaced.KeyPool)
	}

	// 改 baseUrl 时指定 append 必须拒绝，防止沿用旧密钥。
	newBaseURL := "https://other.example.com/v1"
	if _, err := svc.AdminUpdateChannel(admin, ch.ID, channelssvc.AdminChannelUpdateInput{
		ExpectedUpdatedAt: replaced.UpdatedAt,
		BaseURL:           &newBaseURL,
		APIKeys:           []string{"sk-new-host-444444"},
		APIKeyUpdateMode:  channelssvc.ChannelAPIKeyUpdateModeAppend,
	}); err == nil {
		t.Fatal("expected error when changing baseUrl with apiKeyUpdateMode=append")
	}

	// RoutePolicyHolder：验证 TouchMonitorTimestamp 从 DB 重读刷新最新策略，不以旧内存快照覆盖。
	holderA := channelssvc.NewRoutePolicyHolder(nil)
	holderB := channelssvc.NewRoutePolicyHolder(nil)
	p := channelssvc.DefaultRoutePolicy()
	p.MaxFailoverAttempts = 5
	if _, err := holderA.SavePolicy(context.Background(), db, admin.ID, p, nil); err != nil {
		t.Fatalf("SavePolicy failed: %v", err)
	}
	// holderB 内存仍停留在默认 MaxFailoverAttempts=3，调用 TouchMonitorTimestamp 后必须从库刷新为 5。
	ts := time.Now().UTC().Truncate(time.Second)
	if err := holderB.TouchMonitorTimestamp(context.Background(), db, &ts); err != nil {
		t.Fatalf("TouchMonitorTimestamp failed: %v", err)
	}
	if got := holderB.MaxFailoverAttempts(); got != 5 {
		t.Fatalf("holderB MaxFailoverAttempts = %d, want 5 (reloaded from store)", got)
	}
	if holderB.Policy().LastMonitorRunAt == nil {
		t.Fatal("expected holderB LastMonitorRunAt populated")
	}
}
