package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/observability"
	platformredis "mfncanvas/internal/platform/redis"
)

// TestP0_4_PromptEchoNeverAutoDisablesKey 验证 P0-4 防 Prompt 回显误杀生产 Key：
//   - 非 4xx/5xx（0/200/302）绝不触发熔断或停 Key；
//   - 400/422 自由文本包含宽泛欠费关键词但无结构化错误码，绝不持久化 auto_disabled 也不污染熔断；
//   - 400/422 命中明确 JSON 结构化欠费/停用码（error.code / base_resp.status_msg）正常触发停 Key；
//   - 401/403 与 429+关键词允许停 Key，纯限流 429 不停 Key。
func TestP0_4_PromptEchoNeverAutoDisablesKey(t *testing.T) {
	compiled := CompileRoutePolicy(DefaultRoutePolicy())

	// 1. 非 4xx/5xx 状态码（客户端取消 0、正常 200）绝不触发熔断或停 Key。
	for _, status := range []int{0, 200, 302} {
		d := compiled.MatchCircuitDecisionWithKey("ch-1", "cm-1", "k-1", status, `{"error":{"code":"insufficient_quota"}}`, 0)
		if d.Key != "" || d.ShouldAutoDisableKey {
			t.Fatalf("status=%d must not trigger circuit or auto-disable, got %+v", status, d)
		}
	}

	// 2. 400/422 自由文本回显用户 Prompt（含 "余额不足" / "insufficient_quota"）无结构化欠费码：绝不停 Key。
	for _, tc := range []struct {
		status int
		body   string
	}{
		{400, `{"error":{"type":"invalid_request_error","message":"Prompt rejected: 余额不足 insufficient_quota"}}`},
		{422, `validation failed for prompt: 账户已停用 credit balance is too low`},
	} {
		d := compiled.MatchCircuitDecisionWithKey("ch-1", "cm-1", "k-1", tc.status, tc.body, 0)
		if d.ShouldAutoDisableKey {
			t.Fatalf("status=%d free-text prompt echo must NOT auto-disable key, got %+v", tc.status, d)
		}
		if d.Key != "" {
			t.Fatalf("status=%d free-text prompt echo must NOT poison circuit, got %+v", tc.status, d)
		}
	}

	// 3. 400 带明确结构化欠费码（error.code / base_resp.status_msg）：允许停 Key。
	dQuota := compiled.MatchCircuitDecisionWithKey("ch-1", "cm-1", "k-1", 400, `{"error":{"type":"invalid_request_error","code":"insufficient_quota","message":"quota exhausted"}}`, 0)
	if !dQuota.IsKeyScope || !dQuota.ShouldAutoDisableKey || dQuota.AutoDisableCode != channelsdto.ChannelKeyDisabledCodeQuotaKeyword {
		t.Fatalf("structured insufficient_quota must auto-disable key, got %+v", dQuota)
	}
	dBaseResp := compiled.MatchCircuitDecisionWithKey("ch-1", "cm-1", "k-1", 422, `{"base_resp":{"status_msg":"balance_not_enough"}}`, 0)
	if !dBaseResp.IsKeyScope || !dBaseResp.ShouldAutoDisableKey {
		t.Fatalf("base_resp balance_not_enough must auto-disable key, got %+v", dBaseResp)
	}

	// 4. 401/403 鉴权失败允许停 Key；429 仅命中关键词时停 Key，纯限流不停 Key。
	d403 := compiled.MatchCircuitDecisionWithKey("ch-1", "cm-1", "k-1", 403, `forbidden`, 0)
	if !d403.IsKeyScope || !d403.ShouldAutoDisableKey {
		t.Fatalf("403 must auto-disable key, got %+v", d403)
	}
	d429Quota := compiled.MatchCircuitDecisionWithKey("ch-1", "cm-1", "k-1", 429, `you exceeded your quota: insufficient_quota`, 0)
	if !d429Quota.IsKeyScope || !d429Quota.ShouldAutoDisableKey {
		t.Fatalf("429 + quota keyword must auto-disable key, got %+v", d429Quota)
	}
	d429Rate := compiled.MatchCircuitDecisionWithKey("ch-1", "cm-1", "k-1", 429, `rate limit exceeded`, 15*time.Second)
	if !d429Rate.IsKeyScope || d429Rate.ShouldAutoDisableKey {
		t.Fatalf("plain 429 rate limit must NOT auto-disable key, got %+v", d429Rate)
	}
}

// TestP0_5_P1_15_P2_12_CircuitCacheCapPubSubMGetAndMetrics 验证：
//   - 有 Redis 时本机读缓存上限 3s，到期回源立刻感知他副本解封；Redis 故障时仍降级保持完整窗口；
//   - Pub/Sub channels:circuit:cleared 实时清除另一副本的本机熔断缓存；
//   - IsRouteBlocked 批量 MGet 判定全部 ActiveKeyIDs 熔断；
//   - Prometheus 指标正确采集熔断触发与密钥池枯竭事件。
func TestP0_5_P1_15_P2_12_CircuitCacheCapPubSubMGetAndMetrics(t *testing.T) {
	mr := miniredis.RunT(t)
	origCfg := config.Cfg
	t.Cleanup(func() { config.Cfg = origCfg })
	config.Cfg.RedisAddr = mr.Addr()
	config.Cfg.RedisPassword = ""
	config.Cfg.RedisDB = 0
	config.Cfg.RedisTLS = false
	config.Cfg.RedisPrefix = "test-b2-circuit"

	mgr := platformredis.NewManager()
	t.Cleanup(func() { _ = mgr.Close() })

	metrics := observability.NewMetrics()
	var currentNow atomic.Int64
	baseNow := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	currentNow.Store(baseNow.UnixNano())
	nowFn := func() time.Time { return time.Unix(0, currentNow.Load()).UTC() }

	breakerA := NewRouteCircuitBreaker(mgr)
	breakerA.nowFn = nowFn
	breakerA.SetMetrics(metrics)

	breakerB := NewRouteCircuitBreaker(mgr)
	breakerB.nowFn = nowFn
	breakerB.SetMetrics(metrics)

	subCtx, stopSub := context.WithCancel(context.Background())
	defer stopSub()
	go func() {
		_ = breakerB.StartCircuitClearSubscriber(subCtx)
	}()
	time.Sleep(80 * time.Millisecond)

	// 1. 副本 A 触发单 Key 熔断（10m），副本 B 读到并缓存（缓存刷新上限 3s）。
	breakerA.RecordUpstreamFailureWithKey(context.Background(), "ch-1", "cm-1", "k-1", 401, "invalid_api_key", 0)
	if !breakerB.IsKeyBlocked(context.Background(), "k-1") {
		t.Fatal("replica B must see k-1 blocked from redis")
	}
	if got := metrics.SampleValue("mfncanvas_channel_circuit_trips_total", map[string]string{"scope": "channel_key", "reason": "http_401"}); got != 1 {
		t.Fatalf("circuit trips metric = %v, want 1", got)
	}

	// 2. 副本 A 调用 ClearKeyCircuit 后，Pub/Sub 毫秒级清除副本 B 的本地缓存（无需等待 3s）。
	breakerA.ClearKeyCircuit(context.Background(), "k-1")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !breakerB.IsKeyBlocked(context.Background(), "k-1") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if breakerB.IsKeyBlocked(context.Background(), "k-1") {
		t.Fatal("replica B must clear local circuit cache immediately upon Pub/Sub event")
	}

	// 3. 批量 MGet：k-1 和 k-2 均熔断时线路阻塞，清除 k-2 后立即恢复。
	breakerA.RecordUpstreamFailureWithKey(context.Background(), "ch-1", "cm-1", "k-1", 429, "limit", 60*time.Second)
	breakerA.RecordUpstreamFailureWithKey(context.Background(), "ch-1", "cm-1", "k-2", 429, "limit", 60*time.Second)
	route := CachedLogicalRoute{
		Route:        channelsdto.LogicalModelRoute{ID: "r-1", ChannelModelID: "cm-1"},
		ChannelModel: channelsdto.ChannelModel{ID: "cm-1", ChannelID: "ch-1"},
		ActiveKeyIDs: []string{"k-1", "k-2"},
	}
	if !breakerB.IsRouteBlocked(context.Background(), route) {
		t.Fatal("route must be blocked when all active keys are blocked")
	}
	// 直接在 Redis 删除 k-2 并推进时钟 4s（超过 3s 本地缓存上限），验证即使漏收广播也能在 3s 后感知解封。
	mr.Del(routeHealthKey("channel-key:k-2"))
	currentNow.Store(baseNow.Add(4 * time.Second).UnixNano())
	if breakerB.IsRouteBlocked(context.Background(), route) {
		t.Fatal("replica B must re-check redis after 3s local cache cap and see k-2 unblocked")
	}

	// 4. 全池枯竭时 KeySelector 上报 pool_exhausted 指标。
	selector := NewKeySelector()
	selector.SetMetrics(metrics)
	exhaustedCh := channelsdto.ModelChannel{
		ID:      "ch-ex",
		Enabled: true,
		Keys: []channelsdto.ChannelAPIKey{
			{ID: "k-1", ChannelID: "ch-ex", Status: channelsdto.ChannelKeyStatusActive},
		},
	}
	if _, err := selector.SelectExecutionKey(context.Background(), exhaustedCh, KeySelectOptions{}, breakerA); err == nil {
		t.Fatal("expected pool exhausted error when only active key k-1 is blocked")
	}
	if got := metrics.SampleValue("mfncanvas_channel_key_events_total", map[string]string{"event": "pool_exhausted"}); got != 1 {
		t.Fatalf("pool_exhausted metric = %v, want 1", got)
	}

	// 5. Redis 故障降级：关闭 miniredis 后，已缓存的 k-1 仍按完整 until 窗口（60s）保持熔断。
	mr.Close()
	currentNow.Store(baseNow.Add(10 * time.Second).UnixNano())
	if !breakerA.IsKeyBlocked(context.Background(), "k-1") {
		t.Fatal("breaker must fall back to full local until window when redis is unavailable")
	}
}

// TestP1_23_ReferencePricingWithoutCancelAndFailureNegCache 验证：
//   - singleflight 内首位调用方取消 ctx 不影响同行调用方拿到结果；
//   - models.dev 失败返回后 60s 内命中负缓存，不再重复撞上游。
func TestP1_23_ReferencePricingWithoutCancelAndFailureNegCache(t *testing.T) {
	// 1. 失败负缓存测试
	var failCalls atomic.Int32
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		failCalls.Add(1)
		http.Error(w, "upstream down", http.StatusBadGateway)
	}))
	defer failSrv.Close()

	catFail, err := NewReferencePricingCatalog(nil)
	if err != nil {
		t.Fatal(err)
	}
	catFail.endpoint = failSrv.URL
	catFail.client = failSrv.Client()

	if _, err := catFail.loadModelsDev(context.Background()); err == nil {
		t.Fatal("expected first fetch failure")
	}
	if _, err := catFail.loadModelsDev(context.Background()); err == nil {
		t.Fatal("expected second fetch cached failure")
	}
	if got := failCalls.Load(); got != 1 {
		t.Fatalf("models.dev failure negative cache missed: http calls=%d, want 1", got)
	}

	// 2. singleflight 首位调用方取消不波及同行调用方
	started := make(chan struct{})
	release := make(chan struct{})
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"openai":{"name":"OpenAI","models":{"gpt-test":{"id":"gpt-test","cost":{"input":1.5,"output":6.0}}}}}`))
	}))
	defer okSrv.Close()

	catOK, err := NewReferencePricingCatalog(nil)
	if err != nil {
		t.Fatal(err)
	}
	catOK.endpoint = okSrv.URL
	catOK.client = okSrv.Client()

	ctx1, cancel1 := context.WithCancel(context.Background())
	errCh1 := make(chan error, 1)
	go func() {
		_, loadErr := catOK.loadModelsDev(ctx1)
		errCh1 <- loadErr
	}()
	<-started
	errCh2 := make(chan error, 1)
	go func() {
		entries, loadErr := catOK.loadModelsDev(context.Background())
		if loadErr == nil && len(entries) == 0 {
			errCh2 <- context.DeadlineExceeded
			return
		}
		errCh2 <- loadErr
	}()
	// 立即取消首位调用方 ctx，释放服务端响应，第二个调用方必须成功。
	cancel1()
	close(release)
	if err2 := <-errCh2; err2 != nil {
		t.Fatalf("second caller must succeed despite first caller cancel, got %v", err2)
	}
	<-errCh1
}

// TestP2_13_P2_17_LegacyImageSizeMatrixBoundsAndExhaustedRouteReady 验证：
//   - 传统无 ImageParameters 的图片逻辑模型动态合并 ImageSize 并按 options.size/imageResolution 过滤预设；
//   - computeIntersectionCapabilitySpec 推导 ImageSize 交集；
//   - LogicalModelRouteChannelReady 纳入 !AllKeysExhausted。
func TestP2_13_P2_17_LegacyImageSizeMatrixBoundsAndExhaustedRouteReady(t *testing.T) {
	p1kSquare := CapabilityImageSizePreset{Tier: "1K", Ratio: "1:1", Size: "1024x1024", Width: 1024, Height: 1024}
	p2kSquare := CapabilityImageSizePreset{Tier: "2K", Ratio: "1:1", Size: "2048x2048", Width: 2048, Height: 2048}
	p2kWide := CapabilityImageSizePreset{Tier: "2K", Ratio: "16:9", Size: "2560x1440", Width: 2560, Height: 1440}

	routeA := CapabilitySpec{
		Version:    1,
		Capability: "image",
		Options: map[string]OptionConstraint{
			"size":            {Values: []any{"1024x1024", "2048x2048"}},
			"imageResolution": {Values: []any{"1K", "2K"}},
		},
		ImageSize: &CapabilityImageSize{
			Parameter:   "size",
			DefaultTier: "1K",
			Presets:     []CapabilityImageSizePreset{p1kSquare, p2kSquare},
		},
	}
	routeB := CapabilitySpec{
		Version:    1,
		Capability: "image",
		Options: map[string]OptionConstraint{
			"size":            {Values: []any{"2048x2048", "2560x1440"}},
			"imageResolution": {Values: []any{"2K"}},
		},
		ImageSize: &CapabilityImageSize{
			Parameter:   "size",
			DefaultTier: "2K",
			Presets:     []CapabilityImageSizePreset{p2kSquare, p2kWide},
		},
	}

	// 1. 传统图片逻辑模型裁剪为仅允许 2K + 2048x2048 时，合并后的 ImageSize.Presets 必须同步过滤。
	product := CapabilitySpec{
		Version:    1,
		Capability: "image",
		Options: map[string]OptionConstraint{
			"size":            {Values: []any{"2048x2048"}},
			"imageResolution": {Values: []any{"2K"}},
		},
	}
	merged := CapabilitySpecWithRoutePresets(product, []CapabilitySpec{routeA, routeB})
	if merged.ImageSize == nil || len(merged.ImageSize.Presets) != 1 || merged.ImageSize.Presets[0].Size != "2048x2048" {
		t.Fatalf("filtered legacy ImageSize = %+v, want single 2048x2048 preset", merged.ImageSize)
	}

	// 2. LogicalCapabilityBounds 交集推导必须包含公共 preset（仅 p2kSquare）。
	bounds := LogicalCapabilityBounds([]CapabilitySpec{routeA, routeB})
	if bounds.Intersection.ImageSize == nil || len(bounds.Intersection.ImageSize.Presets) != 1 || bounds.Intersection.ImageSize.Presets[0].Size != "2048x2048" {
		t.Fatalf("intersection ImageSize = %+v, want single common preset 2048x2048", bounds.Intersection.ImageSize)
	}
	if bounds.Union.ImageSize == nil || len(bounds.Union.ImageSize.Presets) != 3 {
		t.Fatalf("union ImageSize = %+v, want 3 presets", bounds.Union.ImageSize)
	}

	// 3. LogicalModelRouteChannelReady 必须拒绝密钥池全部停用/自动停用的枯竭渠道，放行免密渠道。
	route := channelsdto.LogicalModelRoute{Enabled: true, Weight: 100}
	cm := channelsdto.ChannelModel{Enabled: true}
	exhaustedChannel := channelsdto.ModelChannel{
		Enabled: true,
		Keys: []channelsdto.ChannelAPIKey{
			{ID: "k1", Status: channelsdto.ChannelKeyStatusDisabled},
			{ID: "k2", Status: channelsdto.ChannelKeyStatusAutoDisabled},
		},
	}
	if LogicalModelRouteChannelReady(route, cm, exhaustedChannel, true) {
		t.Fatal("route with all keys disabled/auto_disabled must NOT be ready")
	}
	keylessChannel := channelsdto.ModelChannel{Enabled: true}
	if !LogicalModelRouteChannelReady(route, cm, keylessChannel, true) {
		t.Fatal("keyless enabled channel must remain ready")
	}
}
