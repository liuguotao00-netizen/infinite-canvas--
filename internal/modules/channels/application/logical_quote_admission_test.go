package application

import (
	"encoding/json"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/billingrules"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/shared/protocol"
)

func firstDeclarativeProtocolByCapability(t *testing.T, registry *protocol.Registry, capability protocol.Capability) string {
	t.Helper()
	for _, item := range registry.List("", capability, false) {
		if item.ID != "" && item.Execution == "declarative" && item.Enabled {
			return item.ID
		}
	}
	t.Fatalf("no declarative protocol found for capability %s", capability)
	return ""
}

// TestQuoteLogicalModelAppliesDefaultsAndRejectsReferenceLimit 验证 QuoteLogicalModel：
//  1. 执行与下单一致的能力默认值补全（例如自动补齐视频默认时长 videoSeconds，避免误报缺少时长）；
//  2. 将 intent.Inputs 写入 referenceImages 并执行 ValidateTaskCapability，超出参考图上限时明确拒绝。
func TestQuoteLogicalModelAppliesDefaultsAndRejectsReferenceLimit(t *testing.T) {
	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	videoProto := firstDeclarativeProtocolByCapability(t, registry, protocol.CapabilityVideo)
	if err := channelsrepository.NewStore(db).UpsertModelChannel(channelsdto.ModelChannel{
		ID: "ch-quote-1", Name: "视频渠道", APIFormat: channelssvc.ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	capCfg := channelssvc.ModelCapabilityConfig{
		Video: &channelssvc.VideoCapabilityConfig{
			Operations:        []string{"text_to_video", "image_to_video"},
			DefaultOperation:  "text_to_video",
			Resolutions:       []string{"720p", "1080p"},
			DefaultResolution: "720p",
			Ratios:            []string{"16:9"},
			DefaultRatio:      "16:9",
			Duration:          channelssvc.VideoDurationConfig{Selection: "enum", Values: []int{5, 10}, Default: 5},
			References:        channelssvc.VideoReferenceConfig{PromptMaxChars: 4000, MaxImages: 1},
		},
	}
	capRaw, err := json.Marshal(capCfg)
	if err != nil {
		t.Fatal(err)
	}
	var lastQuoteReq ModelPriceQuoteRequest
	svc := mustNewTestService(t, db, Deps{
		ProtocolRegistry:     func() (*protocol.Registry, error) { return registry, nil },
		RequireChannelAccess: func(*gorm.DB, string, string) error { return nil },
		ResolveUserGroupAccess: func(_ *gorm.DB, userID string) (UserGroupAccess, error) {
			return UserGroupAccess{UserID: userID, GroupCode: "default", AllChannels: true, MultiplierBPS: 10_000}, nil
		},
		QuoteModelPrice: func(_ *gorm.DB, req ModelPriceQuoteRequest) (*ModelPriceQuoteResult, error) {
			lastQuoteReq = req
			return &ModelPriceQuoteResult{
				BillingMode: "per_second", Quantity: req.Quantity, BusinessQuantity: req.Quantity,
				AmountMicrocredits: req.Quantity * 200_000, TierID: req.PriceTierID, PricePolicy: req.PricePolicy,
			}, nil
		},
		AppendAudit: func(*gorm.DB, string, string, string, string, string, map[string]any) error { return nil },
	})
	admin := testAdmin()
	cm, err := svc.AdminCreateChannelModel(admin, "ch-quote-1", channelssvc.AdminChannelModelSaveInput{
		ModelKey: "vid-cap-1", ProviderModelKey: "vid-cap-1", DisplayName: "视频能力模型",
		Capability: "video", Protocol: videoProto, Enabled: true,
		BillingMode: "per_second", PriceCurrency: "credits", CapabilityConfig: capRaw,
		PriceTiers: []channelssvc.AdminChannelModelPriceTierInput{{
			ID: "tier-vid-1", Name: "默认按秒", BillingMode: "per_second", UnitPriceMicrocredits: 200_000,
			Enabled: true, PriceConfigured: true,
			CostPricing: &pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 100_000},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	logical, err := svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code: "vid-logical-default", Name: "视频逻辑模型", Capability: "video", Enabled: true,
		PricePolicy: "channel",
		CapabilitySpec: channelssvc.CapabilitySpec{
			Version: 1, Capability: "video",
			Operations: []string{"text_to_video", "image_to_video"},
			Inputs:     map[string]channelssvc.InputConstraint{"image": {Min: 0, Max: 1}},
			Options: map[string]channelssvc.OptionConstraint{
				"vquality":     {Values: []any{"720p", "1080p"}},
				"size":         {Values: []any{"16:9"}},
				"videoSeconds": {Values: []any{5, 10}},
			},
		},
		// 刻意不配置 logical DefaultOptions，验证渠道模型能力合同默认值补全生效。
		DefaultOptions: map[string]any{},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: cm.ID, Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 请求未传 videoSeconds 时，经能力默认值补全为 5 秒并正确报价。
	quote, err := svc.QuoteLogicalModel("u-1", logical.ID, channelssvc.ModelRequestIntent{
		Capability: "video", Operation: "text_to_video", Options: map[string]any{},
	})
	if err != nil {
		t.Fatalf("QuoteLogicalModel without explicit videoSeconds must apply default=5s, got err=%v", err)
	}
	if quote.Quantity != 5 || lastQuoteReq.Quantity != 5 {
		t.Fatalf("expected admitted default quantity=5, got quote=%#v req=%#v", quote, lastQuoteReq)
	}

	// 2. 参考图片数超出 MaxImages=1 必须被拒绝。
	if _, err := svc.QuoteLogicalModel("u-1", logical.ID, channelssvc.ModelRequestIntent{
		Capability: "video", Operation: "image_to_video",
		Inputs:  map[string]int{"image": 2},
		Options: map[string]any{"videoSeconds": 5},
	}); err == nil {
		t.Fatal("QuoteLogicalModel must reject image count exceeding MaxImages=1")
	}
}

// TestQuoteLogicalModelAdmitsVideoProcessingAndUnifiedCostOnlyRoute 验证视频处理（增强）报价准入推导
// videoSeconds/fpsBand，且 unified 仅成本线路逻辑模型报价不被销售价检查误杀。
func TestQuoteLogicalModelAdmitsVideoProcessingAndUnifiedCostOnlyRoute(t *testing.T) {
	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	videoProto := firstDeclarativeProtocolByCapability(t, registry, protocol.CapabilityVideo)
	if err := channelsrepository.NewStore(db).UpsertModelChannel(channelsdto.ModelChannel{
		ID: "ch-proc-1", Name: "处理渠道", APIFormat: channelssvc.ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	durationUnsupported := false
	capCfg := channelssvc.ModelCapabilityConfig{
		Video: &channelssvc.VideoCapabilityConfig{
			Operations:        []string{channelssvc.VideoProcessingOperationEnhance},
			DefaultOperation:  channelssvc.VideoProcessingOperationEnhance,
			Resolutions:       []string{"720p", "1080p"},
			DefaultResolution: "1080p",
			DurationSupported: &durationUnsupported,
			References:        channelssvc.VideoReferenceConfig{PromptMaxChars: 4000, MaxVideos: 1},
			Processing: &channelssvc.VideoProcessingConfig{
				FPSPolicy:        channelssvc.VideoProcessingFPSUserSelect,
				FPSOptions:       []int{30, 60},
				MaxSourceSeconds: 180,
			},
		},
	}
	capRaw, err := json.Marshal(capCfg)
	if err != nil {
		t.Fatal(err)
	}
	var lastQuoteReq ModelPriceQuoteRequest
	svc := mustNewTestService(t, db, Deps{
		ProtocolRegistry:     func() (*protocol.Registry, error) { return registry, nil },
		RequireChannelAccess: func(*gorm.DB, string, string) error { return nil },
		ResolveUserGroupAccess: func(_ *gorm.DB, userID string) (UserGroupAccess, error) {
			return UserGroupAccess{UserID: userID, GroupCode: "default", AllChannels: true, MultiplierBPS: 10_000}, nil
		},
		QuoteModelPrice: func(_ *gorm.DB, req ModelPriceQuoteRequest) (*ModelPriceQuoteResult, error) {
			lastQuoteReq = req
			return &ModelPriceQuoteResult{
				BillingMode: "per_second", Quantity: req.Quantity, BusinessQuantity: req.Quantity,
				AmountMicrocredits: req.Quantity * 300_000, TierID: req.PriceTierID, PricePolicy: "unified",
			}, nil
		},
		AppendAudit: func(*gorm.DB, string, string, string, string, string, map[string]any) error { return nil },
	})
	admin := testAdmin()
	// 仅成本线路（PriceConfigured=false, CostPricing.Configured=true）按 fpsBand 分档，支撑 unified 逻辑模型。
	cm, err := svc.AdminCreateChannelModel(admin, "ch-proc-1", channelssvc.AdminChannelModelSaveInput{
		ModelKey: "vid-enhance-1", ProviderModelKey: "vid-enhance-1", DisplayName: "视频增强",
		Capability: "video", Protocol: videoProto, Enabled: true,
		BillingMode: "per_second", PriceCurrency: "credits", CapabilityConfig: capRaw,
		PriceTiers: []channelssvc.AdminChannelModelPriceTierInput{
			{
				ID: "tier-proc-le30", Name: "30帧成本档", Selector: map[string]string{"fpsBand": "le30"},
				BillingMode: "per_second", Enabled: true, PriceConfigured: false,
				CostPricing: &pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 100_000},
			},
			{
				ID: "tier-proc-le60", Name: "60帧成本档", Selector: map[string]string{"fpsBand": "le60"},
				BillingMode: "per_second", Enabled: true, PriceConfigured: false,
				CostPricing: &pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 150_000},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	logical, err := svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code: "vid-enhance-unified", Name: "视频增强统一价", Capability: "video", Enabled: true,
		PricePolicy: "unified", BillingMode: "per_second", UnitPriceMicrocredits: 300_000,
		CapabilitySpec: channelssvc.CapabilitySpec{
			Version: 1, Capability: "video",
			Operations: []string{channelssvc.VideoProcessingOperationEnhance},
			Inputs:     map[string]channelssvc.InputConstraint{"video": {Min: 1, Max: 1}},
			Options: map[string]channelssvc.OptionConstraint{
				"vquality": {Values: []any{"720p", "1080p"}},
				"fpsBand":  {Values: []any{"le30", "le60", "le120"}},
			},
		},
		DefaultOptions: map[string]any{"vquality": "1080p"},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: cm.ID, Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 传入 9500ms 源视频与 fpsBand=le60，应经 ApplyVideoProcessingAdmission 推导 videoSeconds=10、fpsBand=le60 并成功报价。
	quote, err := svc.QuoteLogicalModel("u-1", logical.ID, channelssvc.ModelRequestIntent{
		Capability:                "video",
		Operation:                 channelssvc.VideoProcessingOperationEnhance,
		Inputs:                    map[string]int{"video": 1},
		ReferenceVideoDurationsMs: []int64{9500},
		Options:                   map[string]any{"vquality": "1080p", "fpsBand": "le60"},
	})
	if err != nil {
		t.Fatalf("video enhance quote failed: %v", err)
	}
	if quote.Quantity != 10 || lastQuoteReq.Quantity != 10 || lastQuoteReq.PriceTierID != "tier-proc-le60" {
		t.Fatalf("expected quantity=10 & tier-proc-le60, got quote=%#v req=%#v", quote, lastQuoteReq)
	}
	if quote.PricePolicy != "unified" || quote.ChannelID != "" {
		t.Fatalf("unified quote must sanitize channel fields: %#v", quote)
	}

	// 2. 缺少帧率档位时必须被拒绝。
	if _, err := svc.QuoteLogicalModel("u-1", logical.ID, channelssvc.ModelRequestIntent{
		Capability:                "video",
		Operation:                 channelssvc.VideoProcessingOperationEnhance,
		Inputs:                    map[string]int{"video": 1},
		ReferenceVideoDurationsMs: []int64{9500},
		Options:                   map[string]any{"vquality": "1080p"},
	}); err == nil {
		t.Fatal("missing fpsBand must be rejected")
	}

	// 3. 源视频时长超过 MaxSourceSeconds=180s 时，必须由 ApplyVideoProcessingAdmission 显式拒绝。
	if _, err := svc.QuoteLogicalModel("u-1", logical.ID, channelssvc.ModelRequestIntent{
		Capability:                "video",
		Operation:                 channelssvc.VideoProcessingOperationEnhance,
		Inputs:                    map[string]int{"video": 1},
		ReferenceVideoDurationsMs: []int64{181_000},
		Options:                   map[string]any{"vquality": "1080p", "fpsBand": "le60"},
	}); err == nil || !strings.Contains(err.Error(), "180 秒上限") {
		t.Fatalf("oversized source video must be rejected by ApplyVideoProcessingAdmission, err=%v", err)
	}

	// 4. 后台 FPSOptions=[30, 60] 不含 le120 档位时，报价传 fpsBand=le120 必须返回 400。
	_, err = svc.QuoteLogicalModel("u-1", logical.ID, channelssvc.ModelRequestIntent{
		Capability:                "video",
		Operation:                 channelssvc.VideoProcessingOperationEnhance,
		Inputs:                    map[string]int{"video": 1},
		ReferenceVideoDurationsMs: []int64{9500},
		Options:                   map[string]any{"vquality": "1080p", "fpsBand": "le120"},
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 400 {
		t.Fatalf("fpsBand=le120 outside FPSOptions=[30,60] must return 400, got %v", err)
	}

	// 5. 真实下单（ResolveSystemChannelModelSelection / ValidateTaskCapability）不传 fps 仅传 fpsBand=le30 必返 400。
	execOnlyBand := map[string]any{
		"mode":      "video",
		"operation": channelssvc.VideoProcessingOperationEnhance,
		"config": map[string]any{
			"channelId": "ch-proc-1",
			"model":     "vid-enhance-1",
			"vquality":  "1080p",
			"fpsBand":   "le30",
		},
		"referenceVideos": []any{map[string]any{
			"storageKey": "resource:vid-1",
			"durationMs": 9500,
			"width":      1280,
			"height":     720,
		}},
		"metadata": map[string]any{
			"providerOptions": map[string]any{
				videoProto: map[string]any{"fpsBand": "le30"},
			},
		},
	}
	_, selErr := svc.ResolveSystemChannelModelSelection(db, svc.IsDeclarativeProtocol, Actor{ID: "u-1"}, execOnlyBand, "canvas_video", channelssvc.VideoProcessingOperationEnhance)
	if !errors.As(selErr, &appErr) || appErr.Status != 400 {
		t.Fatalf("ResolveSystemChannelModelSelection must reject fpsBand-only execute request with 400, got %v", selErr)
	}
	valErr := svc.ValidateTaskCapability(db, execOnlyBand)
	if !errors.As(valErr, &appErr) || appErr.Status != 400 {
		t.Fatalf("ValidateTaskCapability must reject fpsBand-only execute request with 400, got %v", valErr)
	}

	// 6. 真实下单提供合法具体 fps=30 时通过 ValidateTaskCapability。
	execValidFPS := map[string]any{
		"mode":      "video",
		"operation": channelssvc.VideoProcessingOperationEnhance,
		"config": map[string]any{
			"channelId": "ch-proc-1",
			"model":     "vid-enhance-1",
			"vquality":  "1080p",
		},
		"referenceVideos": []any{map[string]any{
			"storageKey": "resource:vid-1",
			"durationMs": 9500,
			"width":      1280,
			"height":     720,
		}},
		"metadata": map[string]any{
			"providerOptions": map[string]any{
				videoProto: map[string]any{"fps": float64(30)},
			},
		},
	}
	if err := svc.ValidateTaskCapability(db, execValidFPS); err != nil {
		t.Fatalf("ValidateTaskCapability with explicit fps=30 failed: %v", err)
	}
}

// TestVideoResolutionConsistencyAcrossCatalogTiersBillingAndValidation 验证
// "4K" / "4k" / "720" / "720p" / "4kp" 在目录、价档、计费、校验 4 处统一走唯一单源且行为 100% 一致。
func TestVideoResolutionConsistencyAcrossCatalogTiersBillingAndValidation(t *testing.T) {
	capCfg := channelssvc.ModelCapabilityConfig{
		Video: &channelssvc.VideoCapabilityConfig{
			Operations:        []string{"text_to_video"},
			DefaultOperation:  "text_to_video",
			Resolutions:       []string{"720p", "4k"},
			DefaultResolution: "720p",
			Ratios:            []string{"16:9"},
			DefaultRatio:      "16:9",
			Duration:          channelssvc.VideoDurationConfig{Selection: "enum", Values: []int{5}, Default: 5},
		},
	}
	capRaw, err := json.Marshal(capCfg)
	if err != nil {
		t.Fatal(err)
	}
	svc := Service{}

	// 1. 4K / 4k / 720 / 720p 在目录、价档、计费、校验四处完全等价；4kp 严禁误判等于 4k。
	cases := []struct {
		raw       string
		wantCanon string
		valid     bool
	}{
		{raw: "4K", wantCanon: "4k", valid: true},
		{raw: "4k", wantCanon: "4k", valid: true},
		{raw: "720", wantCanon: "720p", valid: true},
		{raw: "720p", wantCanon: "720p", valid: true},
		{raw: "4kp", wantCanon: "4kp", valid: false},
	}
	cm := channelsdto.ChannelModel{
		Capability: "video",
		PriceTiers: []channelsdto.ChannelModelPriceTier{
			{ID: "tier-720p", Enabled: true, PriceConfigured: true, SelectorJSON: `{"vquality":"720"}`},
			{ID: "tier-4k", Enabled: true, PriceConfigured: true, SelectorJSON: `{"vquality":"4K"}`},
		},
	}
	optionConstraint := channelssvc.OptionConstraint{Values: []any{"720p", "4k"}}

	for _, tc := range cases {
		// 计费上下文
		billingCtx := billingrules.BuildBillingQuoteContext(map[string]any{"vquality": tc.raw})
		if billingCtx["vquality"] != tc.wantCanon {
			t.Fatalf("billing context vquality(%q) = %q, want %q", tc.raw, billingCtx["vquality"], tc.wantCanon)
		}
		// 公开目录选择器
		catalogSel := svc.publicCatalogTierSelector(channelsdto.ChannelModelPriceTier{
			SelectorJSON: `{"vquality":"` + tc.raw + `"}`,
		})
		if catalogSel["vquality"] != tc.wantCanon {
			t.Fatalf("catalog selector vquality(%q) = %q, want %q", tc.raw, catalogSel["vquality"], tc.wantCanon)
		}
		// 管理端价档选择器保存校验
		_, normSel, tierErr := normalizePriceTierSelectorJSON("video", capRaw, `{"vquality":"`+tc.raw+`"}`)
		if tc.valid {
			if tierErr != nil || normSel["vquality"] != tc.wantCanon {
				t.Fatalf("admin tier selector(%q) = %#v err=%v, want %q", tc.raw, normSel, tierErr, tc.wantCanon)
			}
		} else if tierErr == nil {
			t.Fatalf("admin tier selector(%q) must be rejected", tc.raw)
		}
		// 能力规格匹配校验 & 价档 SKU 命中
		matchedOpt := channelssvc.MatchOptionConstraint("vquality", optionConstraint, tc.raw)
		matchedCap := channelssvc.MatchVideoResolution(capCfg.Video, tc.raw) != ""
		tier := channelssvc.ChannelModelPriceTierForIntent(cm, channelssvc.ModelRequestIntent{
			Capability: "video",
			Options:    map[string]any{"vquality": tc.raw},
		})
		if matchedOpt != tc.valid || matchedCap != tc.valid || (tier != nil) != tc.valid {
			t.Fatalf("resolution %q inconsistent: MatchOption=%v MatchVideo=%v tier=%#v wantValid=%v",
				tc.raw, matchedOpt, matchedCap, tier, tc.valid)
		}
	}
}

// TestSimulateLogicalModelRouteChecksPriceTierCompatibility 验证管理端路由模拟与运行时选路对规格价档校验一致。
func TestSimulateLogicalModelRouteChecksPriceTierCompatibility(t *testing.T) {
	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	videoProto := firstDeclarativeProtocolByCapability(t, registry, protocol.CapabilityVideo)
	if err := channelsrepository.NewStore(db).UpsertModelChannel(channelsdto.ModelChannel{
		ID: "ch-sim-1", Name: "模拟渠道", APIFormat: channelssvc.ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	capCfg := channelssvc.ModelCapabilityConfig{
		Video: &channelssvc.VideoCapabilityConfig{
			Operations:        []string{"text_to_video"},
			DefaultOperation:  "text_to_video",
			Resolutions:       []string{"720p", "1080p"},
			DefaultResolution: "720p",
			Ratios:            []string{"16:9"},
			DefaultRatio:      "16:9",
			Duration:          channelssvc.VideoDurationConfig{Selection: "enum", Values: []int{5}, Default: 5},
			References:        channelssvc.VideoReferenceConfig{PromptMaxChars: 4000},
		},
	}
	capRaw, err := json.Marshal(capCfg)
	if err != nil {
		t.Fatal(err)
	}
	svc := mustNewTestService(t, db, Deps{
		ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		AppendAudit:      func(*gorm.DB, string, string, string, string, string, map[string]any) error { return nil },
	})
	admin := testAdmin()
	// 720p 配齐销售+成本价档；1080p 仅配销售价档、缺少成本价档。
	// CapabilitySpec 覆盖 720p/1080p，但运行时选路会因 1080p 缺成本价拒绝，管理端模拟必须与运行时一致。
	cm, err := svc.AdminCreateChannelModel(admin, "ch-sim-1", channelssvc.AdminChannelModelSaveInput{
		ModelKey: "vid-sim-1", ProviderModelKey: "vid-sim-1", DisplayName: "1080p缺成本价",
		Capability: "video", Protocol: videoProto, Enabled: true,
		BillingMode: "per_second", PriceCurrency: "credits", CapabilityConfig: capRaw,
		PriceTiers: []channelssvc.AdminChannelModelPriceTierInput{
			{
				ID: "tier-720", Name: "720p", Selector: map[string]string{"vquality": "720p"},
				BillingMode: "per_second", UnitPriceMicrocredits: 100_000, Enabled: true, PriceConfigured: true,
				CostPricing: &pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 50_000},
			},
			{
				ID: "tier-1080-no-cost", Name: "1080p无成本", Selector: map[string]string{"vquality": "1080p"},
				BillingMode: "per_second", UnitPriceMicrocredits: 200_000, Enabled: true, PriceConfigured: true,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	logical, err := svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code: "vid-sim-logical", Name: "模拟一致性模型", Capability: "video", Enabled: true,
		PricePolicy: "channel",
		CapabilitySpec: channelssvc.CapabilitySpec{
			Version: 1, Capability: "video",
			Operations: []string{"text_to_video"},
			Options: map[string]channelssvc.OptionConstraint{
				"vquality":     {Values: []any{"720p", "1080p"}},
				"size":         {Values: []any{"16:9"}},
				"videoSeconds": {Values: []any{5}},
			},
		},
		DefaultOptions: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: cm.ID, Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatal(err)
	}
	intent1080 := channelssvc.ModelRequestIntent{
		Capability: "video", Operation: "text_to_video",
		Options: map[string]any{"vquality": "1080p", "size": "16:9", "videoSeconds": 5},
	}
	sim, err := svc.SimulateLogicalModelRoute(admin, logical.ID, intent1080)
	if err != nil {
		t.Fatal(err)
	}
	if len(sim.Candidates) != 1 || sim.Candidates[0].Matched || sim.Candidates[0].InPool {
		t.Fatalf("simulation must mark route without 1080p price tier as unmatched/not-in-pool: %#v", sim.Candidates)
	}
	// 运行时选路同样应拒绝 1080p，两者 100% 一致。
	if _, err := svc.ResolveLogicalModel(UserGroupAccess{UserID: "u-1", AllChannels: true}, logical.ID, intent1080); err == nil {
		t.Fatal("runtime routing must also reject 1080p without price tier")
	}
}
