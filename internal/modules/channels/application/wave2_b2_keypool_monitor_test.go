package application

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/testutil/testdb"
)

// TestWave2B2_KeyPoolNoDeadFallbackBatchLimitAndDelete409 验证：
//   - 所有 Key 停用后 GetModelChannel/GetModelChannelMeta 绝不回填死 Key 到 channel.APIKey；
//   - ListModelChannels 零解密元数据 + AcquireChannelRuntime 单把按需解密；
//   - AdminCreateChannel / AdminUpdateChannel 超过 100 条 Key 返回 400；
//   - AdminDeleteChannelKey 在途任务绑定时返回 409 Conflict 阻断，无在途任务时允许删除。
func TestWave2B2_KeyPoolNoDeadFallbackBatchLimitAndDelete409(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ctx := context.Background()
	admin := Actor{ID: "admin-b2", Role: "admin"}
	metrics := observability.NewMetrics()

	var activeTaskCount int64 = 2
	svc, err := New(db, Deps{
		Metrics: metrics,
		CountActiveTasksUsingChannelKey: func(_ *gorm.DB, keyID string) (int64, error) {
			return activeTaskCount, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 超过 100 条 Key 创建拦截。
	tooMany := make([]string, 101)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("sk-overflow-%03d", i)
	}
	if _, createErr := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name:    "超限渠道",
		BaseURL: "https://api.example.com",
		APIKeys: tooMany,
	}); createErr == nil {
		t.Fatal("AdminCreateChannel with >100 keys must fail")
	}

	// 2. 创建正常双 Key 渠道，验证 ListModelChannels 零解密、AcquireChannelRuntime 按需单把解密。
	created, err := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name:    "双Key渠道",
		BaseURL: "https://api.example.com",
		APIKeys: []string{"sk-live-alpha-1111", "sk-live-beta-2222"},
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	listed, err := channelsrepository.NewStore(db).ListModelChannels()
	if err != nil || len(listed) != 1 {
		t.Fatalf("list channels len=%d err=%v", len(listed), err)
	}
	if listed[0].APIKey != "" {
		t.Fatalf("ListModelChannels must not populate plaintext APIKey, got %q", listed[0].APIKey)
	}
	for _, k := range listed[0].Keys {
		if k.APIKey != "" {
			t.Fatalf("ListModelChannels must not decrypt pool keys, got plaintext for %s", k.ID)
		}
	}

	// AdminUpdateChannel 超 100 条 Key 拦截。
	if _, updErr := svc.AdminUpdateChannel(admin, created.ID, channelssvc.AdminChannelUpdateInput{
		ExpectedUpdatedAt: created.UpdatedAt,
		APIKeys:           tooMany,
	}); updErr == nil {
		t.Fatal("AdminUpdateChannel with >100 keys must fail")
	}

	// AcquireChannelRuntime 按需单把解密。
	rt, found, err := svc.AcquireChannelRuntime(ctx, db, created.ID, channelssvc.KeySelectOptions{})
	if err != nil || !found || rt.APIKey == "" || rt.SelectedKeyID == "" {
		t.Fatalf("AcquireChannelRuntime = %+v found=%v err=%v", rt, found, err)
	}

	// 3. 在途任务占用时删除 Key 返回 409 Conflict。
	_, delErr := svc.AdminDeleteChannelKey(ctx, admin, created.ID, rt.SelectedKeyID)
	var appErr *kernel.AppError
	if !errors.As(delErr, &appErr) || appErr.Reason != kernel.ReasonConflict {
		t.Fatalf("expected 409 conflict when active tasks use key, got %v", delErr)
	}

	// 停用全部 Key 后，GetModelChannel 绝不回填任何死 Key 到 channel.APIKey。
	disabledStatus := channelsdto.ChannelKeyStatusDisabled
	for _, k := range listed[0].Keys {
		if _, err := svc.AdminUpdateChannelKey(ctx, admin, created.ID, k.ID, channelsdto.ChannelKeyUpdateInput{Status: &disabledStatus}); err != nil {
			t.Fatalf("disable key %s: %v", k.ID, err)
		}
	}
	reloaded, ok, err := channelsrepository.NewStore(db).GetModelChannel(created.ID)
	if err != nil || !ok {
		t.Fatalf("GetModelChannel err=%v ok=%v", err, ok)
	}
	if reloaded.APIKey != "" {
		t.Fatalf("GetModelChannel must NEVER fall back to disabled key, got %q", reloaded.APIKey)
	}

	// 无在途任务占用时允许删除。
	activeTaskCount = 0
	if _, err := svc.AdminDeleteChannelKey(ctx, admin, created.ID, rt.SelectedKeyID); err != nil {
		t.Fatalf("expected delete key to succeed when no active tasks, got %v", err)
	}
}

// TestWave2B2_MonitorProbeCASAndCircuitGranularity 验证 P1-12 巡检四重加固：
//   - UpdateChannelAPIKeyProbeResult 不推翻管理员并发手动 disabled；
//   - 静态 /models 返回 200 不清除渠道级 5xx 熔断，真实模型探针通过才清除；
//   - HTTP 500 正文含数字 "401" 子串不误停 Key；
//   - ctx 取消时不覆写失败结果也不停 Key。
func TestWave2B2_MonitorProbeCASAndCircuitGranularity(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ctx := context.Background()
	admin := Actor{ID: "admin-mon", Role: "admin"}
	metrics := observability.NewMetrics()
	pool := outbound.NewPool()
	defer pool.Close()

	var statusMode atomic.Int32 // 0=200 /models, 1=500 with "40199", 2=404 /models
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch statusMode.Load() {
		case 1:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"message":"upstream trace 40199 temporary error"}}`))
		case 2:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"models endpoint not found"}}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"gpt-4o-mini"}]}`))
		}
	}))
	defer srv.Close()

	// 允许测试本地 httptest 地址出站。
	prevAllowed := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prevAllowed })

	svc, err := New(db, Deps{Pool: pool, Metrics: metrics})
	if err != nil {
		t.Fatal(err)
	}
	created, err := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name:    "巡检测试渠道",
		BaseURL: srv.URL,
		APIKeys: []string{"sk-probe-test-123456"},
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := channelsrepository.NewStore(db)
	chMeta, _, err := repo.GetModelChannelMeta(created.ID)
	if err != nil || len(chMeta.Keys) != 1 {
		t.Fatalf("channel meta keys=%d err=%v", len(chMeta.Keys), err)
	}
	keyMeta := chMeta.Keys[0]

	// 1. Probe CAS：将 Key 置为 disabled 后，即使 recoverIfAutoDisabled=true 也绝不恢复为 active。
	disabled := channelsdto.ChannelKeyStatusDisabled
	if _, _, err := repo.UpdateChannelAPIKey(ctx, created.ID, keyMeta.ID, nil, &disabled); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateChannelAPIKeyProbeResult(ctx, keyMeta.ID, true, 12, "", true); err != nil {
		t.Fatal(err)
	}
	afterCAS, _, err := repo.GetChannelAPIKey(created.ID, keyMeta.ID)
	if err != nil || afterCAS.Status != channelsdto.ChannelKeyStatusDisabled {
		t.Fatalf("manual disabled key must NOT be overturned by probe recovery, status=%q err=%v", afterCAS.Status, err)
	}
	// 恢复为 active 继续后续测试。
	active := channelsdto.ChannelKeyStatusActive
	if _, _, err := repo.UpdateChannelAPIKey(ctx, created.ID, keyMeta.ID, nil, &active); err != nil {
		t.Fatal(err)
	}

	// 2. 静态 /models 返回 200：仅清 ClearKeyCircuit，不误清整渠 5xx 熔断。
	policy := channelssvc.DefaultRoutePolicy()
	policy.StatusCodeRules = append(policy.StatusCodeRules, channelsdto.StatusCodeCircuitRule{
		StartCode: 500, EndCode: 599, Scope: channelssvc.RouteCircuitScopeChannel, TTLSeconds: 300,
	})
	svc.deps.CircuitBreaker.SetPolicy(policy)
	svc.deps.CircuitBreaker.RecordUpstreamFailureWithKey(ctx, created.ID, "", keyMeta.ID, 429, "limit", 60)
	svc.deps.CircuitBreaker.RecordUpstreamFailure(ctx, created.ID, "", 502, "gateway error", 0)
	if !svc.deps.CircuitBreaker.IsKeyBlocked(ctx, keyMeta.ID) || !svc.deps.CircuitBreaker.IsChannelBlocked(ctx, created.ID) {
		t.Fatal("precondition: both key and channel should be blocked")
	}

	var recovered, disabledCnt atomic.Int64
	svc.probeSingleChannelKey(ctx, chMeta, keyMeta, policy, nil, &recovered, &disabledCnt)
	if svc.deps.CircuitBreaker.IsKeyBlocked(ctx, keyMeta.ID) {
		t.Fatal("static /models 200 must clear key circuit")
	}
	if !svc.deps.CircuitBreaker.IsChannelBlocked(ctx, created.ID) {
		t.Fatal("static /models 200 must NOT clear channel-level 5xx circuit")
	}

	// 2b. /models 返回 404 回退真实文本模型探针通过时，清除整渠 5xx 熔断。
	if err := repo.SaveChannelModelWithPriceTiers(&channelsdto.ChannelModel{
		ChannelID: created.ID, ModelKey: "gpt-probe", ProviderModelKey: "gpt-probe",
		DisplayName: "探针文本模型", Capability: "text", Protocol: "openai-chat-completions", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	statusMode.Store(2)
	modelProbeCalled := false
	svc.probeSingleChannelKey(ctx, chMeta, keyMeta, policy, func(_ context.Context, probe channelssvc.ChannelModelProbe) error {
		modelProbeCalled = true
		return nil
	}, &recovered, &disabledCnt)
	if !modelProbeCalled {
		t.Fatal("expected fallback model probe on /models 404")
	}
	if svc.deps.CircuitBreaker.IsChannelBlocked(ctx, created.ID) {
		t.Fatal("passing real model probe must clear channel-level 5xx circuit")
	}

	// 3. HTTP 500 正文包含数字 "40199"：绝不因裸子串 "401" 误停 Key。
	statusMode.Store(1)
	svc.probeSingleChannelKey(ctx, chMeta, keyMeta, policy, nil, &recovered, &disabledCnt)
	after500, _, err := repo.GetChannelAPIKey(created.ID, keyMeta.ID)
	if err != nil || after500.Status != channelsdto.ChannelKeyStatusActive {
		t.Fatalf("HTTP 500 containing '40199' must NOT auto-disable key, status=%q", after500.Status)
	}

	// 4. ctx 取消守卫：传入已取消 ctx 不覆写 last_probe_ok。
	if err := repo.UpdateChannelAPIKeyProbeResult(ctx, keyMeta.ID, true, 5, "", false); err != nil {
		t.Fatal(err)
	}
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	svc.probeSingleChannelKey(canceledCtx, chMeta, keyMeta, policy, nil, &recovered, &disabledCnt)
	afterCancel, _, err := repo.GetChannelAPIKey(created.ID, keyMeta.ID)
	if err != nil || !afterCancel.LastProbeOK {
		t.Fatalf("canceled probe must not overwrite last_probe_ok=true, got %+v", afterCancel)
	}
}
