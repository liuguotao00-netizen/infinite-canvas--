package application

import (
	"context"
	"encoding/json"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/shared/protocol"
)

func seedVideoDraftRoutingFixture(t *testing.T, db *gorm.DB, svc Service, defaultRes string, withDraft bool, channelID, modelKey string, tiers []channelssvc.AdminChannelModelPriceTierInput) channelssvc.AdminChannelModelDetail {
	t.Helper()
	if err := channelsrepository.NewStore(db).UpsertModelChannel(channelsdto.ModelChannel{
		ID: channelID, Name: "渠道-" + channelID, APIFormat: channelssvc.ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	capCfg := channelssvc.ModelCapabilityConfig{
		Version: 1,
		Video: &channelssvc.VideoCapabilityConfig{
			Operations:        []string{"text_to_video", "image_to_video", "reference_to_video"},
			DefaultOperation:  "text_to_video",
			Resolutions:       []string{"480p", "720p", "1080p", "4k"},
			DefaultResolution: defaultRes,
			Ratios:            []string{"16:9", "adaptive"},
			DefaultRatio:      "16:9",
			Duration:          channelssvc.VideoDurationConfig{Selection: "range", Min: 4, Max: 30, Step: 1, Default: 5},
			References:        channelssvc.VideoReferenceConfig{PromptMaxChars: 4000, MaxImages: 9},
		},
	}
	if withDraft {
		channelssvc.AssignVideoDraft(capCfg.Video, protocol.VideoDraftCapability{
			Resolution:       "480p",
			FinalResolutions: []string{"720p", "1080p", "4k"},
			ReferenceOnly:    true,
		}, true)
	}
	capRaw, err := json.Marshal(capCfg)
	if err != nil {
		t.Fatal(err)
	}
	proto := "volcengine-ark-seedance-25"
	if !withDraft {
		proto = firstDeclarativeProtocolByCapability(t, testRegistry(t), protocol.CapabilityVideo)
	}
	cm, err := svc.AdminCreateChannelModel(testAdmin(), channelID, channelssvc.AdminChannelModelSaveInput{
		ModelKey: modelKey, ProviderModelKey: modelKey, DisplayName: modelKey,
		Capability: "video", Protocol: proto, Enabled: true,
		BillingMode: "per_second", PriceCurrency: "credits", CapabilityConfig: capRaw,
		PriceTiers: tiers,
	})
	if err != nil {
		t.Fatal(err)
	}
	// AdminCreateChannelModel 经 normalizeVideoCapabilityOnSave 会按真实插件重新计算 Draft；
	// 当 proto 为 volcengine-ark-seedance-25 且 modelKey 为 doubao-seedance-2-5-260628 时会自动挂载 Draft。
	return cm
}

func standardVideoDraftTiers(prefix string) []channelssvc.AdminChannelModelPriceTierInput {
	return []channelssvc.AdminChannelModelPriceTierInput{
		{
			ID: prefix + "-480p", Name: "480p", Selector: map[string]string{"vquality": "480p"},
			BillingMode: "per_second", UnitPriceMicrocredits: 100_000, Enabled: true, PriceConfigured: true,
			CostPricing: &pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 50_000},
		},
		{
			ID: prefix + "-720p", Name: "720p", Selector: map[string]string{"vquality": "720p"},
			BillingMode: "per_second", UnitPriceMicrocredits: 200_000, Enabled: true, PriceConfigured: true,
			CostPricing: &pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 100_000},
		},
		{
			ID: prefix + "-1080p", Name: "1080p", Selector: map[string]string{"vquality": "1080p"},
			BillingMode: "per_second", UnitPriceMicrocredits: 400_000, Enabled: true, PriceConfigured: true,
			CostPricing: &pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 200_000},
		},
		{
			ID: prefix + "-4k", Name: "4k", Selector: map[string]string{"vquality": "4k"},
			BillingMode: "per_second", UnitPriceMicrocredits: 800_000, Enabled: true, PriceConfigured: true,
			CostPricing: &pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 400_000},
		},
	}
}

// TestSystemChannelVideoDraftResolutionAppliedBeforePriceTierSelection 验证系统渠道模式：
//  1. 创建 480p 样片（未传 vquality）在绑定 priceTierId 前就归一化为 480p 并命中 480p 价档；
//  2. 创建样片显式传非法分辨率（如 1080p）直接 返回 400 错误，绝不静默改写；
//  3. 模型默认分辨率为 480p 时，升成片未传 vquality 正确落入 FinalResolutions[0]（720p）并按 720p 价档扣费；
//  4. 升成片传 4k 时准确命中 4k 价档（无 4k vs 2160p 互掐）。
func TestSystemChannelVideoDraftResolutionAppliedBeforePriceTierSelection(t *testing.T) {
	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	svc := mustNewTestService(t, db, Deps{
		ProtocolRegistry:     func() (*protocol.Registry, error) { return registry, nil },
		RequireChannelAccess: func(*gorm.DB, string, string) error { return nil },
		ResolveUserGroupAccess: func(_ *gorm.DB, userID string) (UserGroupAccess, error) {
			return UserGroupAccess{UserID: userID, GroupCode: "default", AllChannels: true, MultiplierBPS: 10_000}, nil
		},
		AppendAudit: func(*gorm.DB, string, string, string, string, string, map[string]any) error { return nil },
	})
	cm := seedVideoDraftRoutingFixture(t, db, svc, "480p", true, "ch-sys-draft", "doubao-seedance-2-5-260628", standardVideoDraftTiers("sys"))

	// 1. 创建样片（空 vquality）→ 480p 价档。
	createResolved, err := svc.ResolveSystemChannelModelSelection(db, svc.IsDeclarativeProtocol, testAdmin(), map[string]any{
		"mode":     "video",
		"metadata": map[string]any{"videoDraft": true},
		"config":   map[string]any{"channelId": cm.ChannelID, "model": cm.ModelKey, "videoSeconds": "5"},
	}, "canvas_video", "text_to_video")
	if err != nil {
		t.Fatalf("draft create selection failed: %v", err)
	}
	createCfg := createResolved["config"].(map[string]any)
	if createCfg["vquality"] != "480p" || createCfg["priceTierId"] != "sys-480p" {
		t.Fatalf("draft create resolved = %#v, want vquality=480p & tier=sys-480p", createCfg)
	}

	// 2. 创建样片显式传 1080p → 直接 400 拒绝。
	if _, err := svc.ResolveSystemChannelModelSelection(db, svc.IsDeclarativeProtocol, testAdmin(), map[string]any{
		"mode":     "video",
		"metadata": map[string]any{"videoDraft": true},
		"config":   map[string]any{"channelId": cm.ChannelID, "model": cm.ModelKey, "vquality": "1080p", "videoSeconds": "5"},
	}, "canvas_video", "text_to_video"); err == nil || !strings.Contains(err.Error(), "480p") {
		t.Fatalf("explicit 1080p draft create must fail, got err=%v", err)
	}

	// 3. 模型 DefaultResolution=480p，升成片未传 vquality → 必须落入 FinalResolutions[0] (720p) 并命中 sys-720p 价档！
	finalizeDefault, err := svc.ResolveSystemChannelModelSelection(db, svc.IsDeclarativeProtocol, testAdmin(), map[string]any{
		"mode":     "video",
		"metadata": map[string]any{"videoDraftProviderTaskId": "cgt-draft-1"},
		"config":   map[string]any{"channelId": cm.ChannelID, "model": cm.ModelKey, "videoSeconds": "5"},
	}, "canvas_video", "text_to_video")
	if err != nil {
		t.Fatalf("finalize without vquality failed: %v", err)
	}
	finCfg := finalizeDefault["config"].(map[string]any)
	if finCfg["vquality"] != "720p" || finCfg["priceTierId"] != "sys-720p" {
		t.Fatalf("finalize default resolved = %#v, want vquality=720p & tier=sys-720p", finCfg)
	}

	// 4. 升成片传 4k → 准确命中 sys-4k 价档且通过 ValidateTaskCapability。
	finalize4K, err := svc.ResolveSystemChannelModelSelection(db, svc.IsDeclarativeProtocol, testAdmin(), map[string]any{
		"mode":     "video",
		"metadata": map[string]any{"videoDraftProviderTaskId": "cgt-draft-1"},
		"config":   map[string]any{"channelId": cm.ChannelID, "model": cm.ModelKey, "vquality": "4k", "videoSeconds": "5"},
	}, "canvas_video", "text_to_video")
	if err != nil {
		t.Fatalf("finalize 4k selection failed: %v", err)
	}
	fin4KCfg := finalize4K["config"].(map[string]any)
	if fin4KCfg["vquality"] != "4k" || fin4KCfg["priceTierId"] != "sys-4k" {
		t.Fatalf("finalize 4k resolved = %#v, want vquality=4k & tier=sys-4k", fin4KCfg)
	}
	if err := svc.ValidateTaskCapability(db, finalize4K); err != nil {
		t.Fatalf("ValidateTaskCapability(finalize 4k) failed: %v", err)
	}
}

// TestLogicalModelProjectsVideoDraftAndFiltersUnsupportedRoutes 验证多路由逻辑模型：
//  1. PublicLogicalModels 正确投影 VideoDraft（且仅在存在支持 Draft 的健康线路时投影）；
//  2. 创建样片自动跳过高优先级但不支持 Draft 的线路，选中支持 Draft 的线路并绑定 480p 价档；
//  3. 逻辑模型报价与路由模拟同样过滤不支持 Draft 的线路并按 480p 报价；
//  4. 无任何支持 Draft 线路的逻辑模型创建样片时明确返回 400 错误。
func TestLogicalModelProjectsVideoDraftAndFiltersUnsupportedRoutes(t *testing.T) {
	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	breaker := channelssvc.NewRouteCircuitBreaker(nil)
	var lastQuoteReq ModelPriceQuoteRequest
	svc := mustNewTestService(t, db, Deps{
		CircuitBreaker:       breaker,
		ProtocolRegistry:     func() (*protocol.Registry, error) { return registry, nil },
		RequireChannelAccess: func(*gorm.DB, string, string) error { return nil },
		ResolveUserGroupAccess: func(_ *gorm.DB, userID string) (UserGroupAccess, error) {
			return UserGroupAccess{UserID: userID, GroupCode: "default", AllChannels: true, MultiplierBPS: 10_000}, nil
		},
		QuoteModelPrice: func(_ *gorm.DB, req ModelPriceQuoteRequest) (*ModelPriceQuoteResult, error) {
			lastQuoteReq = req
			unit := int64(200_000)
			if strings.HasSuffix(req.PriceTierID, "-480p") {
				unit = 100_000
			}
			return &ModelPriceQuoteResult{
				BillingMode: "per_second", Quantity: req.Quantity, BusinessQuantity: req.Quantity,
				AmountMicrocredits: req.Quantity * unit, TierID: req.PriceTierID, PricePolicy: req.PricePolicy,
			}, nil
		},
		AppendAudit: func(*gorm.DB, string, string, string, string, string, map[string]any) error { return nil },
	})

	// Route A：高优先级（200）但不支持 Draft；Route B：低优先级（100）支持 Seedance 2.5 Draft。
	cmNoDraft := seedVideoDraftRoutingFixture(t, db, svc, "720p", false, "ch-no-draft", "plain-video-model", standardVideoDraftTiers("plain"))
	cmWithDraft := seedVideoDraftRoutingFixture(t, db, svc, "720p", true, "ch-with-draft", "doubao-seedance-2-5-260628", standardVideoDraftTiers("draft"))

	logical, err := svc.SaveAdminLogicalModel(testAdmin(), "", channelssvc.LogicalModelRequest{
		Code: "seedance-multi-route", Name: "多路由样片模型", Capability: "video", Enabled: true,
		PricePolicy: "channel",
		CapabilitySpec: channelssvc.CapabilitySpec{
			Version: 1, Capability: "video",
			Operations: []string{"text_to_video", "image_to_video"},
			Inputs:     map[string]channelssvc.InputConstraint{"image": {Min: 0, Max: 9}},
			Options: map[string]channelssvc.OptionConstraint{
				"vquality":     {Values: []any{"480p", "720p", "1080p", "4k"}},
				"size":         {Values: []any{"16:9", "adaptive"}},
				"videoSeconds": {Values: []any{5, 10}},
			},
		},
		DefaultOptions: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5},
		Routes: []channelssvc.LogicalRouteRequest{
			{ChannelModelID: cmNoDraft.ID, Enabled: true, Priority: 200, Weight: 100},
			{ChannelModelID: cmWithDraft.ID, Enabled: true, Priority: 100, Weight: 100},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 前台逻辑模型目录必须投影出 VideoDraft（480p -> 720p/1080p/4k）。
	models, err := svc.PublicLogicalModelsForUser(testAdmin(), nil)
	if err != nil || len(models) != 1 {
		t.Fatalf("PublicLogicalModelsForUser = (%#v, %v)", models, err)
	}
	if models[0].VideoDraft == nil || models[0].VideoDraft.Resolution != "480p" || !models[0].VideoDraft.ReferenceOnly || len(models[0].VideoDraft.FinalResolutions) != 3 {
		t.Fatalf("PublicLogicalModel.VideoDraft = %#v, want 480p -> [720p,1080p,4k] refOnly=true", models[0].VideoDraft)
	}

	// 2. 普通视频选路命中高优先级 Route A；创建样片选路必须跳过 Route A，命中 Route B 且绑定 480p 价档！
	_, regularRouted, err := svc.ResolveLogicalModelTaskSelection(db, "u-1", logical.ID, map[string]any{
		"mode":   "video",
		"config": map[string]any{"size": "16:9", "videoSeconds": "5"},
	}, "canvas_video", "text_to_video", "")
	if err != nil || regularRouted.ChannelModel.ID != cmNoDraft.ID {
		t.Fatalf("regular route = (%#v, %v), want cmNoDraft", regularRouted, err)
	}

	draftResolvedInput, draftRouted, err := svc.ResolveLogicalModelTaskSelection(db, "u-1", logical.ID, map[string]any{
		"mode":     "video",
		"metadata": map[string]any{"videoDraft": true},
		"config":   map[string]any{"size": "16:9", "videoSeconds": "5"},
	}, "canvas_video", "text_to_video", "")
	if err != nil {
		t.Fatalf("draft route selection failed: %v", err)
	}
	if draftRouted.ChannelModel.ID != cmWithDraft.ID {
		t.Fatalf("draft routed to unsupported model %s, want %s", draftRouted.ChannelModel.ID, cmWithDraft.ID)
	}
	if draftRouted.PriceTier == nil || draftRouted.PriceTier.ID != "draft-480p" {
		t.Fatalf("draft priceTier = %#v, want draft-480p", draftRouted.PriceTier)
	}
	draftCfg := draftResolvedInput["config"].(map[string]any)
	if draftCfg["vquality"] != "480p" || draftCfg["priceTierId"] != "draft-480p" {
		t.Fatalf("draft resolved config = %#v, want vquality=480p & tier=draft-480p", draftCfg)
	}

	// 3. QuoteLogicalModel 携带 VideoDraft Create=true 必须路由到支持 Draft 的线路并按 480p 报价。
	quote, err := svc.QuoteLogicalModel("u-1", logical.ID, channelssvc.ModelRequestIntent{
		Capability: "video",
		Operation:  "text_to_video",
		VideoDraft: &protocol.VideoDraftRequest{Create: true},
		Options:    map[string]any{"size": "16:9", "videoSeconds": 5},
	})
	if err != nil {
		t.Fatalf("QuoteLogicalModel(draft) failed: %v", err)
	}
	if lastQuoteReq.PriceTierID != "draft-480p" || quote.AmountMicrocredits != 500_000 {
		t.Fatalf("draft quote = (%#v, req=%#v), want draft-480p & 500_000", quote, lastQuoteReq)
	}

	// 4. 熔断支持 Draft 的路由后，PublicLogicalModel.VideoDraft 必须清空为 nil 且不再路由到已熔断线路。
	svc.RecordLogicalRouteUpstreamFailure(context.Background(), cmWithDraft.ChannelID, cmWithDraft.ID, 401, "", 0)
	afterBlock, err := svc.PublicLogicalModelsForUser(testAdmin(), nil)
	if err != nil || len(afterBlock) != 1 {
		t.Fatalf("PublicLogicalModelsForUser(after block) = (%#v, %v)", afterBlock, err)
	}
	if afterBlock[0].VideoDraft != nil {
		t.Fatalf("blocked draft route must not project VideoDraft: %#v", afterBlock[0].VideoDraft)
	}

	// 5. 仅含不支持 Draft 线路的逻辑模型：不投影 VideoDraft，创建样片返回明确错误。
	plainLogical, err := svc.SaveAdminLogicalModel(testAdmin(), "", channelssvc.LogicalModelRequest{
		Code: "plain-only-video", Name: "无样片模型", Capability: "video", Enabled: true,
		PricePolicy: "channel",
		CapabilitySpec: channelssvc.CapabilitySpec{
			Version: 1, Capability: "video",
			Operations: []string{"text_to_video"},
			Options: map[string]channelssvc.OptionConstraint{
				"vquality":     {Values: []any{"480p", "720p"}},
				"size":         {Values: []any{"16:9"}},
				"videoSeconds": {Values: []any{5}},
			},
		},
		DefaultOptions: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: cmNoDraft.ID, Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.ResolveLogicalModelTaskSelection(db, "u-1", plainLogical.ID, map[string]any{
		"mode":     "video",
		"metadata": map[string]any{"videoDraft": true},
		"config":   map[string]any{"size": "16:9", "videoSeconds": "5"},
	}, "canvas_video", "text_to_video", ""); err == nil || !strings.Contains(err.Error(), "不支持视频样片") {
		t.Fatalf("plain logical model draft create must fail clearly, got err=%v", err)
	}
}

// TestResolveLogicalVideoDraftRequiredRouteSpecificErrors 验证当 requiredRouteID 非空时：
// 指定线路不存在/已停用/熔断中/无权访问，必须返回对应精确错误，不再笼统报“当前模型不支持视频样片模式”。
func TestResolveLogicalVideoDraftRequiredRouteSpecificErrors(t *testing.T) {
	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	breaker := channelssvc.NewRouteCircuitBreaker(nil)
	allowChannel := true
	svc := mustNewTestService(t, db, Deps{
		CircuitBreaker:       breaker,
		ProtocolRegistry:     func() (*protocol.Registry, error) { return registry, nil },
		RequireChannelAccess: func(*gorm.DB, string, string) error { return nil },
		ResolveUserGroupAccess: func(_ *gorm.DB, userID string) (UserGroupAccess, error) {
			if allowChannel {
				return UserGroupAccess{UserID: userID, GroupCode: "default", AllChannels: true, MultiplierBPS: 10_000}, nil
			}
			return UserGroupAccess{UserID: userID, GroupCode: "restricted", AllChannels: false, AllowedChannels: map[string]bool{}, MultiplierBPS: 10_000}, nil
		},
		AppendAudit: func(*gorm.DB, string, string, string, string, string, map[string]any) error { return nil },
	})

	cmWithDraft := seedVideoDraftRoutingFixture(t, db, svc, "720p", true, "ch-req-draft", "doubao-seedance-2-5-260628", standardVideoDraftTiers("reqdraft"))
	cmFallback := seedVideoDraftRoutingFixture(t, db, svc, "720p", true, "ch-req-draft-2", "doubao-seedance-2-5-260628", standardVideoDraftTiers("reqdraft2"))
	logical, err := svc.SaveAdminLogicalModel(testAdmin(), "", channelssvc.LogicalModelRequest{
		Code: "seedance-required-route", Name: "指定线路样片模型", Capability: "video", Enabled: true,
		PricePolicy: "channel",
		CapabilitySpec: channelssvc.CapabilitySpec{
			Version: 1, Capability: "video",
			Operations: []string{"text_to_video"},
			Options: map[string]channelssvc.OptionConstraint{
				"vquality":     {Values: []any{"480p", "720p", "1080p", "4k"}},
				"size":         {Values: []any{"16:9"}},
				"videoSeconds": {Values: []any{5}},
			},
		},
		DefaultOptions: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5},
		Routes: []channelssvc.LogicalRouteRequest{
			{ChannelModelID: cmWithDraft.ID, Enabled: true, Priority: 200, Weight: 100},
			{ChannelModelID: cmFallback.ID, Enabled: true, Priority: 100, Weight: 100},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(logical.Routes) < 1 {
		t.Fatal("expected at least 1 route")
	}
	targetRouteID := logical.Routes[0].ID

	upgradeInput := func() map[string]any {
		return map[string]any{
			"mode":     "video",
			"metadata": map[string]any{"videoDraftProviderTaskId": "cgt-draft-1"},
			"config":   map[string]any{"size": "16:9", "videoSeconds": "5", "vquality": "1080p"},
		}
	}

	// 1. 指定线路不存在。
	if _, _, err := svc.ResolveLogicalModelTaskSelection(db, "u-1", logical.ID, upgradeInput(), "canvas_video", "text_to_video", "route-not-exist"); err == nil || !strings.Contains(err.Error(), "不存在") || strings.Contains(err.Error(), "不支持视频样片") {
		t.Fatalf("missing requiredRouteID err = %v", err)
	}

	// 2. 指定线路无权访问。
	allowChannel = false
	if _, _, err := svc.ResolveLogicalModelTaskSelection(db, "u-1", logical.ID, upgradeInput(), "canvas_video", "text_to_video", targetRouteID); err == nil || !strings.Contains(err.Error(), "无权") || strings.Contains(err.Error(), "不支持视频样片") {
		t.Fatalf("forbidden requiredRouteID err = %v", err)
	}
	allowChannel = true

	// 3. 指定线路已熔断。
	svc.RecordLogicalRouteUpstreamFailure(context.Background(), cmWithDraft.ChannelID, cmWithDraft.ID, 401, "", 0)
	if _, _, err := svc.ResolveLogicalModelTaskSelection(db, "u-1", logical.ID, upgradeInput(), "canvas_video", "text_to_video", targetRouteID); err == nil || !strings.Contains(err.Error(), "熔断") || strings.Contains(err.Error(), "不支持视频样片") {
		t.Fatalf("blocked requiredRouteID err = %v", err)
	}

	// 4. 指定线路已停用（更新为 disabled）。
	updated, err := svc.SaveAdminLogicalModel(testAdmin(), logical.ID, channelssvc.LogicalModelRequest{
		Code: "seedance-required-route", Name: "指定线路样片模型", Capability: "video", Enabled: true,
		PricePolicy: "channel",
		CapabilitySpec: channelssvc.CapabilitySpec{
			Version: 1, Capability: "video",
			Operations: []string{"text_to_video"},
			Options: map[string]channelssvc.OptionConstraint{
				"vquality":     {Values: []any{"480p", "720p", "1080p", "4k"}},
				"size":         {Values: []any{"16:9"}},
				"videoSeconds": {Values: []any{5}},
			},
		},
		DefaultOptions: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5},
		Routes: []channelssvc.LogicalRouteRequest{
			{ChannelModelID: cmWithDraft.ID, Enabled: false, Priority: 200, Weight: 100},
			{ChannelModelID: cmFallback.ID, Enabled: true, Priority: 100, Weight: 100},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var disabledRouteID string
	for _, r := range updated.Routes {
		if r.ChannelModelID == cmWithDraft.ID {
			disabledRouteID = r.ID
		}
	}
	if _, _, err := svc.ResolveLogicalModelTaskSelection(db, "u-1", logical.ID, upgradeInput(), "canvas_video", "text_to_video", disabledRouteID); err == nil || !strings.Contains(err.Error(), "停用") || strings.Contains(err.Error(), "不支持视频样片") {
		t.Fatalf("disabled requiredRouteID err = %v", err)
	}
}

// TestExternalUserGroupAccessPropagatesDBError 验证 external.go 透传底层数据库故障，
// 绝不再将数据库错误吞成 400 "用户不存在"。
func TestExternalUserGroupAccessPropagatesDBError(t *testing.T) {
	db := testdb.OpenTestDB(t)
	dbErr := errors.New("postgres connection reset by peer")
	svc := mustNewTestService(t, db, Deps{
		ResolveUserGroupAccess: func(_ *gorm.DB, _ string) (UserGroupAccess, error) {
			return UserGroupAccess{}, dbErr
		},
	})
	intent := channelssvc.ModelRequestIntent{Capability: "video", Operation: "text_to_video"}
	if _, err := svc.ResolveLogicalModelForUser("u-1", "lm-1", intent); !errors.Is(err, dbErr) {
		t.Fatalf("ResolveLogicalModelForUser err = %v, want dbErr", err)
	}
	if _, err := svc.ResolveLogicalModelForUserExcluding("u-1", "lm-1", intent, []string{"r-1"}); !errors.Is(err, dbErr) {
		t.Fatalf("ResolveLogicalModelForUserExcluding err = %v, want dbErr", err)
	}
	if _, _, err := svc.ResolveLogicalModelTaskSelection(db, "u-1", "lm-1", map[string]any{"mode": "video"}, "canvas_video", "text_to_video", "r-1"); !errors.Is(err, dbErr) {
		t.Fatalf("ResolveLogicalModelTaskSelection(requiredRouteID) err = %v, want dbErr", err)
	}
	if _, err := svc.PublicLogicalModelsForUser(Actor{ID: "u-1"}, nil); !errors.Is(err, dbErr) {
		t.Fatalf("PublicLogicalModelsForUser err = %v, want dbErr", err)
	}
}
