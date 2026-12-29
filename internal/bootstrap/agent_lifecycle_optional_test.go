package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/handler/bridge"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/runtime"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	"mfncanvas/internal/modules/canvas/document"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationsvc "mfncanvas/internal/modules/generation/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/config"
	pricevalue "mfncanvas/internal/shared/pricing"
)

type offlineAgentRunner struct{}

func (offlineAgentRunner) StartSession(context.Context, runtime.Request) (runtime.Session, error) {
	return nil, errors.New("agent runner offline")
}
func (offlineAgentRunner) ActiveSession(string) (runtime.Session, bool) { return nil, false }
func (offlineAgentRunner) Shutdown()                                    {}

// TestCoreBusinessWithOfflineAgentRunner 验证已装配 Agent 但 runner 离线时：
// Run 显式失败为 runtime_start_failed，普通画布编辑、上传、手动生成和真实预占仍可用。
func TestCoreBusinessWithOfflineAgentRunner(t *testing.T) {
	tempDataDir := t.TempDir()
	t.Setenv("DATA_DIR", tempDataDir)
	prevDataDir := config.Cfg.DataDir
	config.Cfg.DataDir = tempDataDir
	t.Cleanup(func() { config.Cfg.DataDir = prevDataDir })

	prevPluginDir := config.Cfg.CanvasOfficialPluginDir
	absPluginDir, err := filepath.Abs(filepath.Join("..", "..", "plugin-packages"))
	if err != nil {
		t.Fatal(err)
	}
	config.Cfg.CanvasOfficialPluginDir = absPluginDir
	t.Cleanup(func() { config.Cfg.CanvasOfficialPluginDir = prevPluginDir })

	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersmodel.User{ID: "u-offline-agent", Username: "u-offline-agent", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now, UpdatedAt: now}
	if err := store.Where("id = ?", user.ID).FirstOrCreate(&user).Error; err != nil {
		t.Fatal(err)
	}
	channelID, imageModel, textModel := "ch-offline-agent", "img-offline", "text-offline"
	channelRepo := channelsrepository.NewStore(store)
	if err := channelRepo.UpsertModelChannel(channelsdto.ModelChannel{ID: channelID, Name: "离线 Agent 测试渠道", Enabled: true, APIFormat: "openai"}); err != nil {
		t.Fatal(err)
	}
	imageProfile, _ := json.Marshal(channelssvc.DefaultModelCapabilityConfigForProtocol("openai-image", "image", "gpt-image-2"))
	if err := channelRepo.SaveChannelModelWithPriceTiers(&channelsdto.ChannelModel{
		ChannelID: channelID, ModelKey: imageModel, ProviderModelKey: "gpt-image-2", DisplayName: "离线图片模型",
		Capability: "image", Protocol: "openai-image", Enabled: true,
		PriceCurrency: billingdto.PriceCurrencyCredits, BillingMode: billingdto.BillingModeFixedRequest,
		CapabilityConfig: imageProfile,
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "tier-offline-image", SelectorKey: "{}", SelectorJSON: "{}", Resolution: "*", ProviderModelKey: "gpt-image-2",
			BillingMode: billingdto.BillingModeFixedRequest, UnitPriceMicrocredits: 500_000, PriceConfigured: true, Enabled: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 200_000},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	textProfile, _ := json.Marshal(channelssvc.DefaultModelCapabilityConfigForProtocol("openai-chat", "text", "gpt-5"))
	if err := channelRepo.SaveChannelModelWithPriceTiers(&channelsdto.ChannelModel{
		ChannelID: channelID, ModelKey: textModel, ProviderModelKey: "gpt-5", DisplayName: "离线文本模型",
		Capability: "text", Protocol: "chat-completion", Enabled: true,
		PriceCurrency: billingdto.PriceCurrencyCredits, BillingMode: billingdto.BillingModeFixedRequest,
		CapabilityConfig: textProfile,
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "tier-offline-text", SelectorKey: "{}", SelectorJSON: "{}", Resolution: "*", ProviderModelKey: "gpt-5",
			BillingMode: billingdto.BillingModeFixedRequest, UnitPriceMicrocredits: 1000, PriceConfigured: true, Enabled: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := billingrepository.NewStore(store).AddPoolAvailable(user.ID, billingdto.CreditPoolGeneral, 20_000_000); err != nil {
		t.Fatal(err)
	}

	ctx := canvasTestContext(user.ID)
	projects := testProjectsForEnv(env)
	if _, err := projects.ApplyCanvasOperations(ctx, "canvas-offline", canvassvc.CanvasOperationsRequest{
		MutationID: "offline-create-canvas",
		Operations: []document.Operation{{Type: "create_canvas", ID: "canvas-offline", Patch: map[string]json.RawMessage{"title": json.RawMessage(`"离线 Agent 画布"`)}}},
	}); err != nil {
		t.Fatalf("创建画布失败: %v", err)
	}
	bridgeServer, err := bridge.NewWithAddr(nil, "127.0.0.1:0", "127.0.0.1")
	if err != nil {
		t.Fatalf("创建共享 Bridge 失败: %v", err)
	}
	agentService := wireAgentWithHealth(agentWiringDeps{
		Cfg:           config.Cfg,
		Store:         store,
		CanvasDocs:    projects.CanvasDocumentService,
		GenerationApp: env.generation,
		UsersApp:      env.users,
		ChannelsApp:   env.channels,
		SettingsApp:   env.settings,
		Runner:        offlineAgentRunner{},
		BridgePort:    bridgeServer,
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	t.Cleanup(func() { agentService.Close(500 * time.Millisecond) })

	created, err := agentService.CreateRun(context.Background(), user.ID, agentdto.CreateRunRequest{
		ConversationID: "c-offline", ProjectID: "canvas-offline", Prompt: "你好", IdempotencyKey: "offline-run-1",
		ModelSelection: agentdto.ModelSelection{ChannelID: channelID, ModelKey: textModel}, MaxCredits: 200, MaxSteps: 5,
	})
	if err != nil {
		t.Fatalf("创建离线 Run 失败: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var row agentmodel.AgentRun
		getErr := store.Where("id = ?", created.Run.ID).First(&row).Error
		if getErr == nil && row.Status == agentdto.RunStatusFailed {
			if row.ErrorCode != "runtime_start_failed" {
				t.Fatalf("runner 离线错误码异常: %+v", row)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("runner 离线 Run 未显式失败: err=%v row=%+v", getErr, row)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// 普通画布编辑、上传、手动生成与真实预占在 Agent 离线时仍完整可用。
	nodeRaw, _ := json.Marshal(map[string]any{"id": "node-offline", "type": "text", "title": "普通节点", "metadata": map[string]any{"content": "hello"}})
	if _, err := projects.ApplyCanvasOperations(ctx, "canvas-offline", canvassvc.CanvasOperationsRequest{
		MutationID: "offline-create-node", BaseRevision: 1,
		Operations: []document.Operation{{Type: "create_node", Node: nodeRaw}},
	}); err != nil {
		t.Fatalf("离线 Agent 时普通画布编辑失败: %v", err)
	}
	uploadCtx := userssvc.WithUser(context.Background(), usersdto.AuthUser{ID: user.ID, Username: user.Username, Role: usersdto.UserRoleUser})
	stored, err := env.storage.UploadUserResourceContext(uploadCtx, user.ID, "offline.txt", "text/plain", []byte("offline upload"), "offline-upload-1", 0, 0, 0)
	if err != nil || stored.ID == "" {
		t.Fatalf("离线 Agent 时普通上传失败: %+v err=%v", stored, err)
	}
	actor := generationapp.Actor{ID: user.ID, Role: string(usersdto.UserRoleUser)}
	input := map[string]any{
		"mode": "image", "operation": "image", "prompt": "离线手动生成",
		"config":          map[string]any{"channelId": channelID, "model": imageModel, "count": "1"},
		"referenceImages": []any{}, "referenceVideos": []any{}, "referenceAudios": []any{},
	}
	manual, err := env.generation.CreateTask(context.Background(), actor, generationsvc.CreateTaskRequest{
		Type: "canvas_image", Operation: "image", Prompt: "离线手动生成", Input: input,
		Source: "canvas", SourceID: "canvas-offline", NodeID: "node-offline", ClientTaskID: "offline-manual-task-1", IdempotencyKey: "offline-manual-key-1",
	})
	if err != nil || manual == nil || manual.Task.ID == "" {
		t.Fatalf("离线 Agent 时手动生成失败: %+v err=%v", manual, err)
	}
	var task generationmodel.Task
	if err := store.Where("id = ?", manual.Task.ID).First(&task).Error; err != nil || task.BillingOrderID == "" {
		t.Fatalf("离线手动任务账单绑定缺失: %+v err=%v", task, err)
	}
	var order billingmodel.BillingOrder
	if err := store.Where("id = ?", task.BillingOrderID).First(&order).Error; err != nil ||
		order.Status != billingdto.BillingStatusRunning || order.ReservedAmountMicrocredits != 500_000 {
		t.Fatalf("离线手动任务真实预占异常: %+v err=%v", order, err)
	}
	var ledger int64
	if err := store.Model(&billingmodel.CreditLedgerEntry{}).
		Where("user_id = ? AND type = ? AND billing_order_id = ?", user.ID, billingdto.CreditLedgerReserve, order.ID).Count(&ledger).Error; err != nil || ledger != 1 {
		t.Fatalf("离线手动任务账本流水数量=%d err=%v", ledger, err)
	}
	account, err := billingrepository.NewStore(store).GetOrCreateCreditAccount(user.ID)
	if err != nil || account.AvailableMicrocredits != 19_500_000 || account.ReservedMicrocredits != 500_000 {
		t.Fatalf("离线 Agent 时手动生成预占余额异常: %+v err=%v", account, err)
	}
}

// TestAgentActivityFailureNeverPretendsIdle 验证 Agent 活动查询失败时：
// sync-status 返回错误且删除画布被阻止；缺少 Busy 查询但有清理回调时也不得删除。
func TestAgentActivityFailureNeverPretendsIdle(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	ctx := canvasTestContext("u-activity-fail")
	clean := testProjectsForEnv(env)
	if _, err := clean.ApplyCanvasOperations(ctx, "canvas-activity", canvassvc.CanvasOperationsRequest{
		MutationID: "activity-create-canvas",
		Operations: []document.Operation{{Type: "create_canvas", ID: "canvas-activity", Patch: map[string]json.RawMessage{"title": json.RawMessage(`"活动异常画布"`)}}},
	}); err != nil {
		t.Fatalf("创建画布失败: %v", err)
	}
	failing := testProjectsForEnv(env)
	failing.AgentActivity = func(context.Context, string, string) (canvassvc.CanvasAgentActivityView, bool, error) {
		return canvassvc.CanvasAgentActivityView{}, false, errors.New("agent activity unavailable")
	}
	failing.AgentBusy = func(*gorm.DB, string, []string) (map[string]canvassvc.CanvasAgentActivityView, error) {
		return nil, errors.New("agent busy unavailable")
	}
	if _, err := failing.CanvasSyncStatus(ctx, "canvas-activity"); err == nil {
		t.Fatal("活动查询失败时 sync-status 不得假装无 Agent 占用")
	}
	if err := failing.DeleteCurrentUserCanvasProject(ctx, "canvas-activity"); err == nil {
		t.Fatal("活动查询失败时不得删除画布")
	}
	if _, _, err := clean.CurrentUserCanvasProject(ctx, "canvas-activity"); err != nil {
		t.Fatalf("删除被拒后画布应保留: %v", err)
	}
	// 缺失占用查询但存在清理回调时必须拒绝删除，不能把未知占用当作空闲。
	partial := testProjectsForEnv(env)
	partial.AgentBusy = nil
	partial.AgentPurge = func(context.Context, *gorm.DB, string, []string) error { return nil }
	if err := partial.DeleteCurrentUserCanvasProject(ctx, "canvas-activity"); err == nil {
		t.Fatal("缺少活动查询时不得执行 Agent 清理并删除画布")
	}
	if _, _, err := clean.CurrentUserCanvasProject(ctx, "canvas-activity"); err != nil {
		t.Fatalf("删除被拒后画布应保留: %v", err)
	}
	// 普通画布编辑本身不依赖 Agent 活动查询。
	if _, err := clean.ApplyCanvasOperations(ctx, "canvas-activity", canvassvc.CanvasOperationsRequest{
		MutationID: "activity-edit-title", BaseRevision: 1,
		Operations: []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"仍可编辑"`), BeforeValue: json.RawMessage(`"活动异常画布"`)}},
	}); err != nil {
		t.Fatalf("活动查询异常不应阻断普通画布编辑: %v", err)
	}
}
