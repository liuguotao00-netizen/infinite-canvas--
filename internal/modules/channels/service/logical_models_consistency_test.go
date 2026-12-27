package service

import (
	"encoding/json"
	"mfncanvas/internal/testutil/testdb"
	"slices"
	"testing"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	pricevalue "mfncanvas/internal/shared/pricing"
)

// TestAdminLogicalModelDiagnosisMatchesRouteCatalog 验证管理端诊断与运行时路由目录在
// unified+token 协议约束及系统渠道启用状态上 100% 一致。
func TestAdminLogicalModelDiagnosisMatchesRouteCatalog(t *testing.T) {
	db := testdb.OpenTestDB(t)
	repo := channelsrepository.NewStore(db)
	if err := repo.UpsertModelChannel(channelsdto.ModelChannel{
		ID: "ch-diag-on", Name: "启用渠道", APIFormat: ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertModelChannel(channelsdto.ModelChannel{
		ID: "ch-diag-off", Name: "停用渠道", APIFormat: ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: false,
	}); err != nil {
		t.Fatal(err)
	}
	// 1. 音频 unified+token 模型：绑定不支持 Token 计费的协议（openai-audio），后台诊断与运行目录都必须判定不可用。
	cmUnsupported := channelsdto.ChannelModel{
		ID: "cm-no-token", ChannelID: "ch-diag-on", ModelKey: "tts-no-token", ProviderModelKey: "tts-no-token",
		DisplayName: "不支持Token音频", Capability: "audio", Protocol: "openai-audio", Enabled: true,
		PriceCurrency: "credits", BillingMode: "fixed_request", PriceVersion: 1,
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "tier-no-token", ChannelModelID: "cm-no-token", SelectorKey: "{}", BillingMode: "fixed_request",
			Enabled: true, PriceConfigured: true, UnitPriceMicrocredits: 1000,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500},
		}},
	}
	if err := repo.SaveChannelModelWithPriceTiers(&cmUnsupported); err != nil {
		t.Fatal(err)
	}
	item := channelsdto.LogicalModel{
		ID: "lm-token-diag", Code: "tts-token-diag", Name: "音频Token诊断", Capability: "audio",
		Enabled: true, PricePolicy: "unified", BillingMode: "token", OutputPriceMicrocredits: 1000,
	}
	rev := channelsdto.LogicalModelRevision{
		ID: "rev-token-diag", LogicalModelID: item.ID, Version: 1,
		CapabilitySpecJSON: `{"version":1,"capability":"audio"}`, DefaultOptionsJSON: `{}`,
	}
	route := channelsdto.LogicalModelRoute{
		ID: "rt-token-diag", LogicalModelRevisionID: rev.ID,
		ChannelModelID: cmUnsupported.ID, Enabled: true, Priority: 100, Weight: 100,
	}
	if err := repo.SaveLogicalModelBundle(&item, &rev, []channelsdto.LogicalModelRoute{route}, true); err != nil {
		t.Fatal(err)
	}

	graph, err := repo.LoadLogicalModelGraph(item.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	systemChannels, err := repo.SystemChannelsByIDs([]string{"ch-diag-on", "ch-diag-off"}, true)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]channelsdto.ModelChannel{}
	for _, ch := range systemChannels {
		byID[ch.ID] = ch
	}
	adminView, err := BuildAdminLogicalModel(item, graph, byID)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := LoadRouteCatalog(db)
	if err != nil {
		t.Fatal(err)
	}
	runtimeRoutes := snapshot.Models[item.ID].Routes
	if len(runtimeRoutes) != 0 {
		t.Fatalf("runtime catalog must exclude unsupported token protocol route, got %d", len(runtimeRoutes))
	}
	if adminView.Available || adminView.Routes[0].Available {
		t.Fatalf("admin diagnosis disagrees with runtime router: admin.Available=%v route.Available=%v", adminView.Available, adminView.Routes[0].Available)
	}

	// 2. 系统渠道被停用时，管理端诊断同样必须标记不可用（与 LoadRouteCatalog 过滤停用渠道一致）。
	cmDisabledChannel := channelsdto.ChannelModel{
		ID: "cm-ch-off", ChannelID: "ch-diag-off", ModelKey: "tts-off", ProviderModelKey: "tts-off",
		DisplayName: "停用渠道模型", Capability: "audio", Protocol: "openai-audio", Enabled: true,
		PriceCurrency: "credits", BillingMode: "fixed_request", PriceVersion: 1,
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "tier-ch-off", ChannelModelID: "cm-ch-off", SelectorKey: "{}", BillingMode: "fixed_request",
			Enabled: true, PriceConfigured: true, UnitPriceMicrocredits: 1000,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500},
		}},
	}
	if err := repo.SaveChannelModelWithPriceTiers(&cmDisabledChannel); err != nil {
		t.Fatal(err)
	}
	audioItem := channelsdto.LogicalModel{
		ID: "lm-ch-off", Code: "tts-ch-off", Name: "停用渠道模型", Capability: "audio",
		Enabled: true, PricePolicy: "channel", BillingMode: "fixed_request",
	}
	audioRev := channelsdto.LogicalModelRevision{
		ID: "rev-ch-off", LogicalModelID: audioItem.ID, Version: 1,
		CapabilitySpecJSON: `{"version":1,"capability":"audio"}`, DefaultOptionsJSON: `{}`,
	}
	audioRoute := channelsdto.LogicalModelRoute{
		ID: "rt-ch-off", LogicalModelRevisionID: audioRev.ID,
		ChannelModelID: cmDisabledChannel.ID, Enabled: true, Priority: 100, Weight: 100,
	}
	if err := repo.SaveLogicalModelBundle(&audioItem, &audioRev, []channelsdto.LogicalModelRoute{audioRoute}, true); err != nil {
		t.Fatal(err)
	}
	audioGraph, err := repo.LoadLogicalModelGraph(audioItem.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	audioAdmin, err := BuildAdminLogicalModel(audioItem, audioGraph, byID)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err = LoadRouteCatalog(db)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Models[audioItem.ID].Routes) != 0 {
		t.Fatalf("runtime catalog must exclude disabled system channel route")
	}
	if audioAdmin.Available || audioAdmin.Routes[0].Available {
		t.Fatalf("admin diagnosis must mark disabled system channel route unavailable: admin=%v route=%v", audioAdmin.Available, audioAdmin.Routes[0].Available)
	}
}

func makeTextThinkingRoute(id string, priority, weight int, enabled bool, thinking *TextThinkingConfig) CachedLogicalRoute {
	var raw string
	if thinking != nil {
		encoded, _ := json.Marshal(ModelCapabilityConfig{Text: &TextCapabilityConfig{Thinking: thinking}})
		raw = string(encoded)
	}
	return CachedLogicalRoute{
		Route:        channelsdto.LogicalModelRoute{ID: id, Enabled: enabled, Priority: priority, Weight: weight},
		ChannelModel: channelsdto.ChannelModel{ID: "cm-" + id, Capability: "text", CapabilityConfigJSON: raw},
	}
}

// TestPublicLogicalThinkingAggregatesMultipleRoutesByIntersection 验证多路由文本逻辑模型的思考深度按交集聚合。
func TestPublicLogicalThinkingAggregatesMultipleRoutesByIntersection(t *testing.T) {
	routeA := makeTextThinkingRoute("rA", 200, 100, true, &TextThinkingConfig{
		Mode: ThinkingModeLevels, Levels: []string{"off", "low", "medium", "high"}, Default: "medium",
	})
	routeB := makeTextThinkingRoute("rB", 100, 100, true, &TextThinkingConfig{
		Mode: ThinkingModeLevels, Levels: []string{"off", "low", "high", "max"}, Default: "low",
	})
	routeNoThinking := makeTextThinkingRoute("rNo", 50, 100, true, nil)
	routeDisabled := makeTextThinkingRoute("rDis", 300, 100, false, nil)

	// 1. 多条支持思考的路由取交集，顺序无关；默认档位选落在交集内的高优路由默认。
	levels, def, ok := publicLogicalThinking(CachedLogicalModel{
		Model:  channelsdto.LogicalModel{Capability: "text"},
		Routes: []CachedLogicalRoute{routeB, routeA, routeDisabled},
	})
	wantLevels := []string{"off", "low", "high"}
	if !ok || !slices.Equal(levels, wantLevels) || def != "low" {
		t.Fatalf("intersection = levels=%v default=%q ok=%v, want levels=%v default=low ok=true", levels, def, ok, wantLevels)
	}

	// 2. 当存在一条启用但不支持思考的路由时，交集仅为 off，不得虚假宣称支持思考。
	levels, def, ok = publicLogicalThinking(CachedLogicalModel{
		Model:  channelsdto.LogicalModel{Capability: "text"},
		Routes: []CachedLogicalRoute{routeA, routeNoThinking},
	})
	if ok || !slices.Equal(levels, []string{"off"}) || def != "off" {
		t.Fatalf("mixed thinking/non-thinking routes = levels=%v default=%q ok=%v, want [off]/off/false", levels, def, ok)
	}
}
