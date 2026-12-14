package service

import (
	"testing"

	"mfncanvas/internal/model"
)

func TestSimulateLogicalModelRouteRequiresAdmin(t *testing.T) {
	_, err := SimulateLogicalModelRoute(model.AuthUser{Role: model.UserRoleUser}, "lm-1", ModelRequestIntent{Capability: "image"})
	if err == nil {
		t.Fatal("expected admin rejection")
	}
}

func TestDiagnoseLogicalRoutesPoolsHighestPriority(t *testing.T) {
	graph := sampleSimulationGraph()
	got := diagnoseLogicalRoutes(graph, map[string]model.ModelChannel{
		"ch": {ID: "ch", Name: "主渠道", Enabled: true},
	}, "image", ModelRequestIntent{Capability: "image"})
	if len(got) != 2 {
		t.Fatalf("candidates = %d", len(got))
	}
	if got[0].ChannelModelKey != "high" || !got[0].InPool || got[0].Blocked {
		t.Fatalf("high priority candidate = %+v", got[0])
	}
	if got[1].ChannelModelKey != "low" || got[1].InPool || !got[1].Matched {
		t.Fatalf("low priority candidate = %+v", got[1])
	}
}

func TestDiagnoseLogicalRoutesBlockedAndUnmatched(t *testing.T) {
	graph := sampleSimulationGraph()
	graph.Routes = append(graph.Routes,
		model.LogicalModelRoute{ID: "off", ChannelModelID: "cm-off", Enabled: false, Priority: 9, Weight: 1},
		model.LogicalModelRoute{ID: "gone", ChannelModelID: "missing", Enabled: true, Priority: 9, Weight: 1},
		model.LogicalModelRoute{ID: "text", ChannelModelID: "cm-text", Enabled: true, Priority: 8, Weight: 1},
	)
	graph.ChannelModels["cm-off"] = pricedChannelModel("cm-off", "off", "image", true)
	graph.ChannelModels["cm-text"] = pricedChannelModel("cm-text", "text-model", "text", true)
	graph.ChannelModels["cm-low"] = pricedChannelModel("cm-low", "low", "image", false)
	got := diagnoseLogicalRoutes(graph, map[string]model.ModelChannel{
		"ch": {ID: "ch", Enabled: false},
	}, "image", ModelRequestIntent{Capability: "image"})
	byID := map[string]RouteSimulationCandidate{}
	for _, item := range got {
		byID[item.RouteID] = item
	}
	if !byID["off"].Blocked || byID["off"].InPool {
		t.Fatalf("disabled route = %+v", byID["off"])
	}
	if !byID["gone"].Blocked || byID["gone"].Matched {
		t.Fatalf("missing model = %+v", byID["gone"])
	}
	if byID["text"].Matched || byID["text"].InPool {
		t.Fatalf("capability mismatch = %+v", byID["text"])
	}
	if !byID["r-high"].Blocked || byID["r-high"].InPool {
		t.Fatalf("disabled channel = %+v", byID["r-high"])
	}
}

func TestDiagnoseLogicalRoutesOptionTier(t *testing.T) {
	graph := sampleSimulationGraph()
	graph.Model.Capability = "video"
	graph.Routes = []model.LogicalModelRoute{graph.Routes[1]}
	channels := map[string]model.ModelChannel{"ch": {ID: "ch", Enabled: true}}
	high := pricedChannelModel("cm-high", "high", "video", true)
	high.PriceTiers = []model.ChannelModelPriceTier{{
		Enabled: true, PriceConfigured: true, SelectorJSON: `{"resolution":"720p"}`,
	}}
	graph.ChannelModels["cm-high"] = high
	miss := diagnoseLogicalRoutes(graph, channels, "video", ModelRequestIntent{
		Capability: "video",
		Options:    map[string]any{"resolution": "1080p"},
	})
	if len(miss) != 1 || miss[0].Matched || miss[0].InPool {
		t.Fatalf("mismatched resolution = %+v", miss)
	}
	high.PriceTiers = []model.ChannelModelPriceTier{{
		Enabled: true, PriceConfigured: true, SelectorJSON: `{"resolution":"1080p"}`,
	}}
	graph.ChannelModels["cm-high"] = high
	hit := diagnoseLogicalRoutes(graph, channels, "video", ModelRequestIntent{
		Capability: "video",
		Options:    map[string]any{"resolution": "1080P"},
	})
	if len(hit) != 1 || !hit[0].Matched || !hit[0].InPool {
		t.Fatalf("matched resolution = %+v", hit)
	}
}

func TestMatchLogicalProductCapability(t *testing.T) {
	item := model.LogicalModel{Capability: "image", Enabled: true, ActiveRevisionID: "rev"}
	if match := matchLogicalProduct(item, "video"); match.Matched {
		t.Fatalf("cross capability matched: %+v", match)
	}
	if match := matchLogicalProduct(item, "image"); !match.Matched {
		t.Fatalf("same capability rejected: %+v", match)
	}
	item.Enabled = false
	if match := matchLogicalProduct(item, "image"); !match.Matched || len(match.Reasons) == 0 {
		t.Fatalf("disabled preview = %+v", match)
	}
}

func sampleSimulationGraph() *model.LogicalModelGraph {
	return &model.LogicalModelGraph{
		Model: model.LogicalModel{
			ID: "lm", Capability: "image", Enabled: true, ActiveRevisionID: "rev",
			PricePolicy: model.PricePolicyChannel,
		},
		Routes: []model.LogicalModelRoute{
			{ID: "r-low", ChannelModelID: "cm-low", Enabled: true, Priority: 1, Weight: 10},
			{ID: "r-high", ChannelModelID: "cm-high", Enabled: true, Priority: 5, Weight: 1},
		},
		ChannelModels: map[string]model.ChannelModel{
			"cm-low":  pricedChannelModel("cm-low", "low", "image", true),
			"cm-high": pricedChannelModel("cm-high", "high", "image", true),
		},
	}
}

func pricedChannelModel(id, key, capability string, enabled bool) model.ChannelModel {
	return model.ChannelModel{
		ID: id, ChannelID: "ch", ModelKey: key, DisplayName: key, Capability: capability, Enabled: enabled,
		PriceTiers: []model.ChannelModelPriceTier{{Enabled: true, PriceConfigured: true}},
	}
}
