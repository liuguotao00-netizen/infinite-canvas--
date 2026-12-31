package application

import (
	"context"
	"testing"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	pricevalue "mfncanvas/internal/shared/pricing"
)

func TestMatchCapabilityAlignedWithIntentOptions(t *testing.T) {
	spec := channelssvc.CapabilitySpec{
		Version:    1,
		Capability: "image",
		Operations: []string{"generations"},
		Inputs:     map[string]channelssvc.InputConstraint{"image": {Min: 0, Max: 4}},
		Options: map[string]channelssvc.OptionConstraint{
			"size": {Values: []any{"1024x1024", "1536x1024"}},
		},
	}
	intent := channelssvc.ModelRequestIntent{
		Capability: "image",
		Operation:  "generations",
		Inputs:     map[string]int{"image": 1},
		Options:    map[string]any{"size": "1024x1024"},
	}
	if got := MatchCapability(spec, intent); !got.Matched {
		t.Fatalf("expected match: %#v", got)
	}
	intent.Options["size"] = "999x999"
	if got := MatchCapability(spec, intent); got.Matched {
		t.Fatalf("expected mismatch: %#v", got)
	}
}

func TestCircuitBreakerReflectedInSimulationAndEligibleRoutes(t *testing.T) {
	breaker := channelssvc.NewRouteCircuitBreaker(nil)
	svc := mustNewTestService(t, nil, Deps{CircuitBreaker: breaker})
	spec := channelssvc.CapabilitySpec{Version: 1, Capability: "text"}
	tier := channelsdto.ChannelModelPriceTier{
		ID: "tier-1", BillingMode: "fixed_request", UnitPriceMicrocredits: 1_000_000,
		PriceConfigured: true, Enabled: true,
		CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500_000},
	}
	routes := []channelssvc.CachedLogicalRoute{
		{
			Route:          channelsdto.LogicalModelRoute{ID: "r-primary", ChannelModelID: "cm-1", Enabled: true, Priority: 100, Weight: 100},
			CapabilitySpec: spec,
			ChannelModel:   channelsdto.ChannelModel{ID: "cm-1", ChannelID: "ch-1", ModelKey: "m1", Capability: "text", Enabled: true, PriceTiers: []channelsdto.ChannelModelPriceTier{tier}},
		},
		{
			Route:          channelsdto.LogicalModelRoute{ID: "r-backup", ChannelModelID: "cm-2", Enabled: true, Priority: 50, Weight: 100},
			CapabilitySpec: spec,
			ChannelModel:   channelsdto.ChannelModel{ID: "cm-2", ChannelID: "ch-2", ModelKey: "m2", Capability: "text", Enabled: true, PriceTiers: []channelsdto.ChannelModelPriceTier{tier}},
		},
	}
	intent := channelssvc.ModelRequestIntent{Capability: "text"}
	access := UserGroupAccess{UserID: "u1", AllChannels: true}

	cached := channelssvc.CachedLogicalModel{
		Model:       channelsdto.LogicalModel{Capability: "text", PricePolicy: "channel"},
		ProductSpec: spec,
		Routes:      routes,
	}

	// 熔断前主线命中 pool。
	diagBefore := svc.sortedRouteDiagnostics(cached, intent, "")
	if len(diagBefore) != 2 || diagBefore[0].Blocked || !diagBefore[0].InPool || diagBefore[1].InPool {
		t.Fatalf("unexpected diagnostics before block: %+v", diagBefore)
	}

	// 401 熔断 ch-1 后：路由模拟必须返回 Blocked=true & InPool=false，备线升级进入候选池，eligible 跳过 ch-1。
	svc.RecordLogicalRouteUpstreamFailure(context.Background(), "ch-1", "cm-1", 401, "", 0)
	diagAfter := svc.sortedRouteDiagnostics(cached, intent, "")
	if !diagAfter[0].Blocked || diagAfter[0].InPool {
		t.Fatalf("primary route should be blocked and out of pool: %+v", diagAfter[0])
	}
	if diagAfter[1].Blocked || !diagAfter[1].InPool {
		t.Fatalf("backup route should enter pool when primary blocked: %+v", diagAfter[1])
	}
	eligible := svc.eligibleLogicalRoutes(access, routes, intent, "channel", nil)
	if len(eligible) != 1 || eligible[0].Route.ID != "r-backup" {
		t.Fatalf("eligible routes should skip blocked primary, got %+v", eligible)
	}
	if !channelssvc.HasHealthyCachedRoute(routes, svc.isLogicalRouteBlocked) {
		t.Fatal("backup route is still healthy")
	}

	// 404 熔断 cm-2 后：全部线路熔断，模型不可用。
	svc.RecordLogicalRouteUpstreamFailure(context.Background(), "ch-2", "cm-2", 404, "", 0)
	if channelssvc.HasHealthyCachedRoute(routes, svc.isLogicalRouteBlocked) {
		t.Fatal("all routes blocked should mark model unavailable")
	}
	if got := svc.eligibleLogicalRoutes(access, routes, intent, "channel", nil); len(got) != 0 {
		t.Fatalf("expected 0 eligible routes when all blocked, got %+v", got)
	}
}
