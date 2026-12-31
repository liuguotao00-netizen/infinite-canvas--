package service

import (
	"context"
	"sync"
	"testing"
	"time"

	channelsdto "mfncanvas/internal/modules/channels/dto"
)

func TestRouteCircuitBreakerKeywordAndCustomPolicy(t *testing.T) {
	now := time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC)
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

	// 中转站即使返回 HTTP 200/500，只要正文命中默认欠费关键词（大小写不敏感），立即整渠道熔断 30m。
	breaker.RecordUpstreamFailure(context.Background(), "ch-a", "cm-a", 500, `{"error":{"message":"Your account has Insufficient_Quota, please recharge"}}`, 0)
	if !breaker.IsRouteBlocked(context.Background(), routeA) || !breaker.IsRouteBlocked(context.Background(), routeASibling) {
		t.Fatal("keyword circuit must block entire channel on insufficient_quota")
	}
	now = now.Add(29*time.Minute + 59*time.Second)
	if !breaker.IsRouteBlocked(context.Background(), routeA) {
		t.Fatal("keyword circuit 30m block must stay active before expiry")
	}
	now = now.Add(2 * time.Second)
	if breaker.IsRouteBlocked(context.Background(), routeA) {
		t.Fatal("keyword circuit 30m block must expire after 30m")
	}

	// 热更新策略：自定义 500-503 状态码区间只熔断单模型 45s，并自定义中文关键词。
	custom := DefaultRoutePolicy()
	custom.MaxFailoverAttempts = 3
	custom.StatusCodeRules = []channelsdto.StatusCodeCircuitRule{
		{StartCode: 500, EndCode: 503, Scope: RouteCircuitScopeChannelModel, TTLSeconds: 45},
	}
	custom.KeywordCircuitTTLSeconds = 120
	custom.BlockedErrorKeywords = []string{"欠费停机"}
	breaker.SetPolicy(custom)

	if got := breaker.MaxFailoverAttempts(); got != 3 {
		t.Fatalf("MaxFailoverAttempts = %d, want 3", got)
	}
	breaker.RecordUpstreamFailure(context.Background(), "ch-a", "cm-a", 502, "bad gateway", 0)
	if !breaker.IsRouteBlocked(context.Background(), routeA) {
		t.Fatal("502 must block channel-model cm-a")
	}
	if breaker.IsRouteBlocked(context.Background(), routeASibling) {
		t.Fatal("channel_model scope must not block sibling model cm-a2")
	}
	now = now.Add(46 * time.Second)
	if breaker.IsRouteBlocked(context.Background(), routeA) {
		t.Fatal("502 45s block must expire")
	}

	// 非 4xx/5xx（如 HTTP 200 / 本地取消 0）绝不触发熔断。
	breaker.RecordUpstreamFailure(context.Background(), "ch-a", "cm-a", 200, "上游提示：账号欠费停机，请充值", 0)
	if breaker.IsRouteBlocked(context.Background(), routeASibling) {
		t.Fatal("HTTP 200 must not trigger circuit breaker")
	}
	// 上游 5xx 错误命中中文关键词触发整渠道 120s 熔断。
	breaker.RecordUpstreamFailure(context.Background(), "ch-a", "cm-a", 500, "上游提示：账号欠费停机，请充值", 0)
	if !breaker.IsRouteBlocked(context.Background(), routeASibling) {
		t.Fatal("custom Chinese keyword must block entire channel on HTTP 500")
	}
}

func TestRouteAffinityTrackerLifecycleAndConcurrency(t *testing.T) {
	now := time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC)
	tracker := NewRouteAffinityTracker(nil)
	tracker.nowFn = func() time.Time { return now }

	if got := tracker.Lookup(context.Background(), "lm-1", "conv-1"); got != "" {
		t.Fatalf("expected empty lookup before bind, got %q", got)
	}
	tracker.Bind(context.Background(), "lm-1", "conv-1", "route-1", 10*time.Minute)
	if got := tracker.Lookup(context.Background(), "lm-1", "conv-1"); got != "route-1" {
		t.Fatalf("Lookup = %q, want route-1", got)
	}
	// 不同会话互不串台。
	if got := tracker.Lookup(context.Background(), "lm-1", "conv-2"); got != "" {
		t.Fatalf("expected isolated affinity for conv-2, got %q", got)
	}
	// 切线成功后迁移到新线路。
	tracker.Bind(context.Background(), "lm-1", "conv-1", "route-2", 10*time.Minute)
	if got := tracker.Lookup(context.Background(), "lm-1", "conv-1"); got != "route-2" {
		t.Fatalf("Lookup after switch = %q, want route-2", got)
	}
	// 过期后自动失效。
	now = now.Add(11 * time.Minute)
	if got := tracker.Lookup(context.Background(), "lm-1", "conv-1"); got != "" {
		t.Fatalf("expected expired affinity empty, got %q", got)
	}

	// 并发读写零竞态检查。
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			key := "conv-race"
			if idx%2 == 0 {
				tracker.Bind(context.Background(), "lm-race", key, "route-a", time.Minute)
			} else {
				_ = tracker.Lookup(context.Background(), "lm-race", key)
			}
		}(i)
	}
	wg.Wait()
}
