package service

import (
	"context"
	"strings"
	"testing"
	"time"

	channelsdto "mfncanvas/internal/modules/channels/dto"
)

func TestKeySelectorRoundRobinPinnedAndSingleKeyCircuit(t *testing.T) {
	ctx := context.Background()
	selector := NewKeySelector()
	breaker := NewRouteCircuitBreaker(nil)

	ch := channelsdto.ModelChannel{
		ID:               "ch-multi",
		Name:             "MultiKey",
		BaseURL:          "https://api.example.com",
		KeySelectionMode: channelsdto.KeySelectionModeRoundRobin,
		Enabled:          true,
		Keys: []channelsdto.ChannelAPIKey{
			{ID: "k-1", ChannelID: "ch-multi", MaskedKey: "sk-1...1111", APIKey: "sk-secret-111111", Status: channelsdto.ChannelKeyStatusActive},
			{ID: "k-2", ChannelID: "ch-multi", MaskedKey: "sk-2...2222", APIKey: "sk-secret-222222", Status: channelsdto.ChannelKeyStatusActive},
			{ID: "k-3", ChannelID: "ch-multi", MaskedKey: "sk-3...3333", APIKey: "sk-secret-333333", Status: channelsdto.ChannelKeyStatusDisabled},
		},
	}

	// 1. 顺序轮询仅命中 active Key（跳过 disabled k-3）。
	r1, err := selector.SelectExecutionKey(ctx, ch, KeySelectOptions{}, breaker)
	if err != nil || r1.SelectedKeyID != "k-1" {
		t.Fatalf("first pick = %q err=%v, want k-1", r1.SelectedKeyID, err)
	}
	r2, err := selector.SelectExecutionKey(ctx, ch, KeySelectOptions{}, breaker)
	if err != nil || r2.SelectedKeyID != "k-2" {
		t.Fatalf("second pick = %q err=%v, want k-2", r2.SelectedKeyID, err)
	}

	// 2. k-1 遇到 429 仅精准熔断 k-1，线路整体保持可用且自动路由到 k-2。
	decision := breaker.RecordUpstreamFailureWithKey(ctx, "ch-multi", "cm-1", "k-1", 429, "rate limit", 30*time.Second)
	if !decision.IsKeyScope || decision.Key != "channel-key:k-1" || decision.ShouldAutoDisableKey {
		t.Fatalf("unexpected 429 decision: %+v", decision)
	}
	route := CachedLogicalRoute{
		ChannelModel: channelsdto.ChannelModel{ID: "cm-1", ChannelID: "ch-multi"},
		ActiveKeyIDs: []string{"k-1", "k-2"},
	}
	if breaker.IsRouteBlocked(ctx, route) {
		t.Fatal("route should remain available when k-2 is still healthy")
	}
	r3, err := selector.SelectExecutionKey(ctx, ch, KeySelectOptions{}, breaker)
	if err != nil || r3.SelectedKeyID != "k-2" {
		t.Fatalf("pick after k-1 blocked = %q err=%v, want k-2", r3.SelectedKeyID, err)
	}

	// 3. 异步任务轮询/取消携带 PinnedKeyID=k-1 时，即便 k-1 处于临时熔断冷却期也必须严格锁定返回 k-1。
	pinned, err := selector.SelectExecutionKey(ctx, ch, KeySelectOptions{PinnedKeyID: "k-1"}, breaker)
	if err != nil || pinned.SelectedKeyID != "k-1" || pinned.APIKey != "sk-secret-111111" {
		t.Fatalf("pinned pick = %+v err=%v", pinned, err)
	}

	// 4. k-2 命中结构化欠费码并开启 AutoDisableInvalidKey 时，整条线路全部 active Key 耗尽，IsRouteBlocked == true。
	d2 := breaker.RecordUpstreamFailureWithKey(ctx, "ch-multi", "cm-1", "k-2", 400, `{"error":{"code":"insufficient_quota","message":"insufficient_quota on account"}}`, 0)
	if !d2.IsKeyScope || !d2.ShouldAutoDisableKey {
		t.Fatalf("expected auto-disable key on structured quota error, got %+v", d2)
	}
	if !breaker.IsRouteBlocked(ctx, route) {
		t.Fatal("route should be blocked when all active keys are blocked")
	}

	// 5. 探活成功主动 ClearKeyCircuit 后线路立即恢复可用。
	breaker.ClearKeyCircuit(ctx, "k-1")
	if breaker.IsRouteBlocked(ctx, route) {
		t.Fatal("route should recover immediately after ClearKeyCircuit")
	}
}

func TestPassiveRecoveryExtendsHoldWindow(t *testing.T) {
	policy := DefaultRoutePolicy()
	policy.MonitorEnabled = true
	policy.ProbeMode = channelsdto.ChannelProbeModePassiveRecovery
	compiled := CompileRoutePolicy(policy)

	d401 := compiled.MatchCircuitDecisionWithKey("ch-1", "cm-1", "k-1", 401, "invalid_api_key", 0)
	if d401.Duration < passiveRecoveryHoldDuration {
		t.Fatalf("passive_recovery 401 hold duration = %v, want >= %v", d401.Duration, passiveRecoveryHoldDuration)
	}
	if !d401.ShouldAutoDisableKey {
		t.Fatal("expected 401 to trigger auto-disable key")
	}

	// 429 仍遵循短限流窗口，不被拉长至 24h。
	d429 := compiled.MatchCircuitDecisionWithKey("ch-1", "cm-1", "k-1", 429, "too many requests", 45*time.Second)
	if d429.Duration != 45*time.Second {
		t.Fatalf("429 duration = %v, want 45s", d429.Duration)
	}

	sanitized := SanitizeSecretFromText("upstream error with key sk-test-secret-9999 rejected", "sk-test-secret-9999")
	if strings.Contains(sanitized, "sk-test-secret-9999") || !strings.Contains(sanitized, "[REDACTED]") {
		t.Fatalf("secret not sanitized: %q", sanitized)
	}
}
