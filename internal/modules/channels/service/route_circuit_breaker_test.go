package service

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/platform/config"
	platformredis "mfncanvas/internal/platform/redis"
)

func TestRouteCircuitBreakerRulesAndExpiration(t *testing.T) {
	now := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	breaker := NewRouteCircuitBreaker(nil)
	breaker.nowFn = func() time.Time { return now }

	routeA := CachedLogicalRoute{
		Route:        channelsdto.LogicalModelRoute{ID: "r-a", ChannelModelID: "cm-a", Enabled: true, Weight: 100},
		ChannelModel: channelsdto.ChannelModel{ID: "cm-a", ChannelID: "ch-a"},
	}
	routeASibling := CachedLogicalRoute{
		Route:        channelsdto.LogicalModelRoute{ID: "r-a2", ChannelModelID: "cm-a2", Enabled: true, Weight: 100},
		ChannelModel: channelsdto.ChannelModel{ID: "cm-a2", ChannelID: "ch-a"},
	}
	routeB := CachedLogicalRoute{
		Route:        channelsdto.LogicalModelRoute{ID: "r-b", ChannelModelID: "cm-b", Enabled: true, Weight: 100},
		ChannelModel: channelsdto.ChannelModel{ID: "cm-b", ChannelID: "ch-b"},
	}

	if got, want := routeHealthKey("channel:ch-a"), platformredis.Key("logical-route-health", "channel:ch-a"); got != want {
		t.Fatalf("unexpected redis key %q want %q", got, want)
	}

	// 401/403 熔断整个渠道 10 分钟（同渠道其他模型路由也同步被熔断）。
	breaker.RecordUpstreamFailure(context.Background(), "ch-a", "cm-a", 401, "", 0)
	if !breaker.IsRouteBlocked(context.Background(), routeA) || !breaker.IsRouteBlocked(context.Background(), routeASibling) {
		t.Fatal("401 must block entire channel for 10m")
	}
	if breaker.IsRouteBlocked(context.Background(), routeB) {
		t.Fatal("401 on ch-a must not block ch-b")
	}
	now = now.Add(9*time.Minute + 59*time.Second)
	if !breaker.IsRouteBlocked(context.Background(), routeA) {
		t.Fatal("401 block must remain active before 10m")
	}
	now = now.Add(2 * time.Second)
	if breaker.IsRouteBlocked(context.Background(), routeA) {
		t.Fatal("401 block must expire after 10m")
	}

	// 403 同样熔断渠道 10 分钟。
	breaker.RecordUpstreamFailure(context.Background(), "ch-a", "cm-a", 403, "", 0)
	if !breaker.IsRouteBlocked(context.Background(), routeASibling) {
		t.Fatal("403 must block entire channel")
	}
	now = now.Add(11 * time.Minute)
	if breaker.IsRouteBlocked(context.Background(), routeA) {
		t.Fatal("403 block must expire after 10m")
	}

	// 404 只熔断该渠道模型 10 分钟，不影响同渠道其他模型。
	breaker.RecordUpstreamFailure(context.Background(), "ch-a", "cm-a", 404, "", 0)
	if !breaker.IsRouteBlocked(context.Background(), routeA) {
		t.Fatal("404 must block matching channel-model")
	}
	if breaker.IsRouteBlocked(context.Background(), routeASibling) {
		t.Fatal("404 must only block specific channel-model, not sibling models on same channel")
	}
	now = now.Add(10*time.Minute + time.Second)
	if breaker.IsRouteBlocked(context.Background(), routeA) {
		t.Fatal("404 block must expire after 10m")
	}

	// 429 默认熔断渠道 30 秒。
	breaker.RecordUpstreamFailure(context.Background(), "ch-b", "cm-b", 429, "", 0)
	if !breaker.IsRouteBlocked(context.Background(), routeB) {
		t.Fatal("429 must block channel")
	}
	now = now.Add(29 * time.Second)
	if !breaker.IsRouteBlocked(context.Background(), routeB) {
		t.Fatal("429 default 30s block must stay active at 29s")
	}
	now = now.Add(2 * time.Second)
	if breaker.IsRouteBlocked(context.Background(), routeB) {
		t.Fatal("429 default 30s block must expire after 30s")
	}

	// 429 若提供 Retry-After 按其时长生效，但上限严格截断在 10 分钟。
	breaker.RecordUpstreamFailure(context.Background(), "ch-b", "cm-b", 429, "", 2*time.Minute)
	now = now.Add(90 * time.Second)
	if !breaker.IsRouteBlocked(context.Background(), routeB) {
		t.Fatal("429 with 2m Retry-After must stay active at 90s")
	}
	now = now.Add(31 * time.Second)
	if breaker.IsRouteBlocked(context.Background(), routeB) {
		t.Fatal("429 with 2m Retry-After must expire after 2m")
	}

	breaker.RecordUpstreamFailure(context.Background(), "ch-b", "cm-b", 429, "", 30*time.Minute)
	now = now.Add(9*time.Minute + 59*time.Second)
	if !breaker.IsRouteBlocked(context.Background(), routeB) {
		t.Fatal("429 with capped 10m Retry-After must stay active before 10m")
	}
	now = now.Add(2 * time.Second)
	if breaker.IsRouteBlocked(context.Background(), routeB) {
		t.Fatal("429 Retry-After must be capped at 10m")
	}

	// 非熔断状态码（400/500 且无欠费关键词）不触发熔断。
	breaker.RecordUpstreamFailure(context.Background(), "ch-b", "cm-b", 400, "invalid param", 0)
	breaker.RecordUpstreamFailure(context.Background(), "ch-b", "cm-b", 500, "internal server error", 0)
	if breaker.IsRouteBlocked(context.Background(), routeB) {
		t.Fatal("400/500 must not trigger route circuit breaker")
	}
}

// TestRouteCircuitBreakerMonotonicExtendConcurrentAndMGet 验证：
// 1. 并发写入 30s 的 429 与 10m 的 401 熔断时，本地与 Redis 截止时间严格保持 10m（绝不被 30s 缩短）；
// 2. IsRouteBlocked 使用单次 MGet，单键存在非数字脏值时不阻断其余键命中熔断。
func TestRouteCircuitBreakerMonotonicExtendConcurrentAndMGet(t *testing.T) {
	mr := miniredis.RunT(t)
	origCfg := config.Cfg
	t.Cleanup(func() { config.Cfg = origCfg })
	config.Cfg.RedisAddr = mr.Addr()
	config.Cfg.RedisPassword = ""
	config.Cfg.RedisDB = 0
	config.Cfg.RedisTLS = false
	config.Cfg.RedisPrefix = "test-rc03"

	mgr := platformredis.NewManager()
	t.Cleanup(func() { _ = mgr.Close() })

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	breaker := NewRouteCircuitBreaker(mgr)
	breaker.nowFn = func() time.Time { return baseNow }

	var wg sync.WaitGroup
	for range 12 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			breaker.RecordUpstreamFailure(context.Background(), "ch-race", "cm-race", 401, "", 0)
		}()
		go func() {
			defer wg.Done()
			breaker.RecordUpstreamFailure(context.Background(), "ch-race", "cm-race", 429, "", 0)
		}()
	}
	wg.Wait()

	wantUntil := baseNow.Add(10 * time.Minute)
	// 本地缓存必须保持 10m 真实截止时间，同时有 Redis 时本地读缓存刷新上限截断为 3s。
	breaker.mu.Lock()
	localEntry := breaker.blocked["channel:ch-race"]
	breaker.mu.Unlock()
	if !localEntry.until.Equal(wantUntil) {
		t.Fatalf("local until = %v, want %v (10m)", localEntry.until, wantUntil)
	}
	if !localEntry.cacheExpireAt.Equal(baseNow.Add(routeCircuitLocalCacheMaxTTL)) {
		t.Fatalf("local cacheExpireAt = %v, want %v (3s cap)", localEntry.cacheExpireAt, baseNow.Add(routeCircuitLocalCacheMaxTTL))
	}
	// Redis 原子 Lua 脚本必须保持 10m 截止时间。
	raw, err := mr.Get(routeHealthKey("channel:ch-race"))
	if err != nil {
		t.Fatalf("redis get: %v", err)
	}
	storedMs, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		t.Fatalf("parse redis millis %q: %v", raw, err)
	}
	if storedMs != wantUntil.UnixMilli() {
		t.Fatalf("redis until = %d, want %d (10m)", storedMs, wantUntil.UnixMilli())
	}

	// 验证 MGet：channel 键存脏数据，但 channel-model 键有效熔断，不得因单键异常漏检。
	if err := mr.Set(routeHealthKey("channel:ch-corrupt"), "not-a-timestamp"); err != nil {
		t.Fatal(err)
	}
	if err := mr.Set(routeHealthKey("channel-model:cm-blocked"), strconv.FormatInt(baseNow.Add(5*time.Minute).UnixMilli(), 10)); err != nil {
		t.Fatal(err)
	}
	freshBreaker := NewRouteCircuitBreaker(mgr)
	freshBreaker.nowFn = func() time.Time { return baseNow }
	corruptRoute := CachedLogicalRoute{
		Route:        channelsdto.LogicalModelRoute{ID: "r-c", ChannelModelID: "cm-blocked"},
		ChannelModel: channelsdto.ChannelModel{ID: "cm-blocked", ChannelID: "ch-corrupt"},
	}
	if !freshBreaker.IsRouteBlocked(context.Background(), corruptRoute) {
		t.Fatal("MGet must not short-circuit on corrupt channel key and must still detect blocked channel-model key")
	}
}

// TestRouteCircuitBreakerAndAffinityDetachCanceledContext 验证传入已取消的 ctx 时：
// 1. 熔断器 block 仍成功写入 Redis（防止 3s 后本机读缓存过期被 Redis 空键反向擦除）；
// 2. ClearChannelCircuit 仍成功删除 Redis 熔断键并发布 Pub/Sub 解封通知；
// 3. RouteAffinityTracker.Bind 仍成功写入 Redis；
// 4. RoutePolicyHolder.publishChanged 仍成功发布 Pub/Sub 策略变更通知。
func TestRouteCircuitBreakerAndAffinityDetachCanceledContext(t *testing.T) {
	mr := miniredis.RunT(t)
	origCfg := config.Cfg
	t.Cleanup(func() { config.Cfg = origCfg })
	config.Cfg.RedisAddr = mr.Addr()
	config.Cfg.RedisPassword = ""
	config.Cfg.RedisDB = 0
	config.Cfg.RedisTLS = false
	config.Cfg.RedisPrefix = "test-t21"

	mgr := platformredis.NewManager()
	t.Cleanup(func() { _ = mgr.Close() })

	client, err := mgr.Client()
	if err != nil {
		t.Fatalf("redis client: %v", err)
	}
	clearSub := client.Subscribe(context.Background(), routeCircuitClearedChannel())
	defer func() { _ = clearSub.Close() }()
	if _, err := clearSub.Receive(context.Background()); err != nil {
		t.Fatalf("subscribe circuit cleared: %v", err)
	}
	policySub := client.Subscribe(context.Background(), platformredis.Key(routePolicyRedisChannel))
	defer func() { _ = policySub.Close() }()
	if _, err := policySub.Receive(context.Background()); err != nil {
		t.Fatalf("subscribe policy changed: %v", err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	baseNow := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	breaker := NewRouteCircuitBreaker(mgr)
	breaker.nowFn = func() time.Time { return baseNow }

	// 1. 已取消上下文写入熔断键仍落 Redis。
	breaker.RecordUpstreamFailure(canceledCtx, "ch-cancel", "cm-cancel", 401, "", 0)
	if !mr.Exists(routeHealthKey("channel:ch-cancel")) {
		t.Fatal("expected circuit breaker redis key written despite canceled ctx")
	}
	// 超过 3s 本地读缓存后仍能从 Redis 读回熔断态（绝不被反向擦除）。
	breaker.nowFn = func() time.Time { return baseNow.Add(10 * time.Second) }
	if !breaker.IsChannelBlocked(context.Background(), "ch-cancel") {
		t.Fatal("channel must stay blocked after local 3s cache expires")
	}

	// 2. 已取消上下文解封仍删除 Redis 键并广播 Pub/Sub。
	breaker.ClearChannelCircuit(canceledCtx, "ch-cancel")
	if mr.Exists(routeHealthKey("channel:ch-cancel")) {
		t.Fatal("expected circuit breaker redis key deleted despite canceled ctx")
	}
	select {
	case msg := <-clearSub.Channel():
		if msg == nil || msg.Payload != "channel:ch-cancel" {
			t.Fatalf("unexpected cleared pubsub msg: %#v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected circuit cleared pubsub message despite canceled ctx")
	}

	// 3. 已取消上下文写入路由亲和仍落 Redis。
	affinity := NewRouteAffinityTracker(mgr)
	affinity.Bind(canceledCtx, "lm-1", "session-1", "route-9", 5*time.Minute)
	freshAffinity := NewRouteAffinityTracker(mgr)
	if got := freshAffinity.Lookup(context.Background(), "lm-1", "session-1"); got != "route-9" {
		t.Fatalf("affinity lookup = %q, want route-9", got)
	}

	// 4. 已取消上下文发布策略变更广播仍落 Pub/Sub。
	holder := NewRoutePolicyHolder(mgr)
	holder.publishChanged(canceledCtx)
	select {
	case msg := <-policySub.Channel():
		if msg == nil || msg.Payload == "" {
			t.Fatalf("unexpected policy pubsub msg: %#v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected route policy changed pubsub message despite canceled ctx")
	}
}
