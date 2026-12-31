package application

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/platform/kernel"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/shared/protocol"
	"mfncanvas/internal/testutil/testdb"
)

func TestP3_HB1_ImageOutOfBoundsRejectedAndBoundsConsistentWithPreview(t *testing.T) {
	db := testdb.OpenTestDB(t)
	repo := channelsrepository.NewStore(db)
	if err := repo.UpsertModelChannel(channelsdto.ModelChannel{
		ID: "ch-hb1", Name: "HB1", APIFormat: channelssvc.ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	imgCap, _ := json.Marshal(channelssvc.ModelCapabilityConfig{
		Version: 1,
		Image: &channelssvc.ImageCapabilityConfig{
			Parameters: []channelssvc.ImageProtocolParameter{
				{Name: "size", Label: "尺寸", Type: "string", Values: []any{"1024x1024"}, Default: "1024x1024"},
			},
			Size: channelssvc.ImageSizeConfig{Values: []string{"1024x1024"}, Default: "1024x1024"},
		},
	})
	cm := channelsdto.ChannelModel{
		ChannelID: "ch-hb1", ModelKey: "img-1", ProviderModelKey: "img-1", DisplayName: "Img 1",
		Capability: "image", Protocol: "openai-images", Enabled: true,
		CapabilityConfig: imgCap, CapabilityConfigJSON: string(imgCap),
		PriceCurrency: "credits", BillingMode: "fixed_request",
		PriceTiers: []channelsdto.ChannelModelPriceTier{
			{
				SelectorKey: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 1000,
				Enabled: true, PriceConfigured: true,
				CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500},
			},
		},
	}
	if err := repo.SaveChannelModelWithPriceTiers(&cm); err != nil {
		t.Fatal(err)
	}

	svc := mustNewTestService(t, db, Deps{})
	// 1. 图片逻辑模型保存传入越界取值（2048x2048 不在线路支持列表中）必须被拒绝，不能被 EffectiveImageParameterSpec 静默清洗绕过。
	_, err := svc.SaveAdminLogicalModel(testAdmin(), "", channelssvc.LogicalModelRequest{
		Code: "img-oob", Name: "越界图模", Capability: "image", Enabled: true,
		PricePolicy: "channel",
		CapabilitySpec: channelssvc.CapabilitySpec{
			Version:    1,
			Capability: "image",
			Operations: []string{"text_to_image"},
			Options: map[string]channelssvc.OptionConstraint{
				"size": {Values: []any{"1024x1024", "2048x2048"}},
			},
			ImageParameters: []protocol.ImageParameter{
				{Name: "size", Label: "尺寸", Type: "string", Values: []any{"1024x1024", "2048x2048"}, Default: "1024x1024"},
			},
		},
		Routes: []channelssvc.LogicalRouteRequest{
			{ChannelModelID: cm.ID, Enabled: true, Priority: 10, Weight: 100},
		},
	})
	if err == nil {
		t.Fatal("expected out-of-bounds image parameter value to be rejected on save, got nil")
	}

	// 2. 非连续数值区间绝不伪合并成跨空洞连续区间，且预览得到的 Union 必然通过保存校验。
	lo1, hi1, step1 := 1.0, 4.0, 1.0
	lo2, hi2, step2 := 8.0, 10.0, 1.0
	routeSpecs := []channelssvc.CapabilitySpec{
		{Version: 1, Capability: "video", Operations: []string{"text_to_video"}, Options: map[string]channelssvc.OptionConstraint{
			"videoSeconds": {Min: &lo1, Max: &hi1, Step: &step1},
		}},
		{Version: 1, Capability: "video", Operations: []string{"text_to_video"}, Options: map[string]channelssvc.OptionConstraint{
			"videoSeconds": {Min: &lo2, Max: &hi2, Step: &step2},
		}},
	}
	bounds := channelssvc.LogicalCapabilityBounds(routeSpecs)
	secConstraint := bounds.Union.Options["videoSeconds"]
	if secConstraint.Min != nil || secConstraint.Max != nil {
		t.Fatalf("disjoint numeric ranges must not be merged into continuous [1,10] with hole, got %#v", secConstraint)
	}
	if channelssvc.MatchOptionConstraint("videoSeconds", secConstraint, 6) {
		t.Fatalf("hole value 6 must not match union constraint: %#v", secConstraint)
	}
	if err := channelssvc.ValidateProductSpecWithinRoutes(bounds.Union, routeSpecs); err != nil {
		t.Fatalf("preview union must pass save validation, got err=%v", err)
	}

	// 3. 预览必须反映 LogicalModelRouteBillingReady，并在无计费就绪线路时输出清晰 warnings。
	unpriced := channelsdto.ChannelModel{
		ChannelID: "ch-hb1", ModelKey: "img-unpriced", ProviderModelKey: "img-unpriced", DisplayName: "Unpriced",
		Capability: "image", Protocol: "openai-images", Enabled: true,
		CapabilityConfig: imgCap, CapabilityConfigJSON: string(imgCap),
		PriceCurrency: "credits", BillingMode: "fixed_request",
	}
	if err := repo.SaveChannelModelWithPriceTiers(&unpriced); err != nil {
		t.Fatal(err)
	}
	preview, err := svc.PreviewLogicalModelCapability(testAdmin(), channelssvc.LogicalCapabilityPreviewRequest{
		Capability:  "image",
		PricePolicy: "channel",
		Routes: []channelssvc.LogicalRouteRequest{
			{ChannelModelID: unpriced.ID, Enabled: true, Priority: 10, Weight: 100},
		},
	})
	if err != nil {
		t.Fatalf("PreviewLogicalModelCapability failed: %v", err)
	}
	if preview.ActiveRouteCount != 0 || len(preview.RouteSpecs) != 1 || preview.RouteSpecs[0].BillingReady {
		t.Fatalf("unpriced route must not be billingReady: %#v", preview)
	}
	if len(preview.Warnings) == 0 {
		t.Fatalf("expected clear warning when no billing-ready routes exist")
	}

	// 4. CapabilitySpecWithPriceTiers 在 unified 策略纳入纯成本档。
	videoSpec := channelssvc.CapabilitySpec{
		Version: 1, Capability: "video", Operations: []string{"text_to_video"},
		Options: map[string]channelssvc.OptionConstraint{
			"vquality": {Values: []any{"720p", "1080p"}},
		},
	}
	costOnlyModel := channelsdto.ChannelModel{
		Capability: "video",
		PriceTiers: []channelsdto.ChannelModelPriceTier{
			{
				Enabled: true, PriceConfigured: false, BillingMode: "fixed_request",
				SelectorJSON: `{"vquality":"1080p"}`,
				CostPricing:  pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 300},
			},
		},
	}
	unifiedTightened := channelssvc.CapabilitySpecWithPriceTiers(videoSpec, costOnlyModel, "unified")
	if got := unifiedTightened.Options["vquality"].Values; len(got) != 1 || got[0] != "1080p" {
		t.Fatalf("unified policy must tighten video spec using cost-only tiers, got %#v", got)
	}

	// 5. 文本 thinkingLevel（always 模式不含 off）前后台真实交集口径一致。
	textBounds := channelssvc.LogicalCapabilityBounds([]channelssvc.CapabilitySpec{
		{Version: 1, Capability: "text", Options: map[string]channelssvc.OptionConstraint{"thinkingLevel": {Values: []any{"low", "high"}}}},
		{Version: 1, Capability: "text", Options: map[string]channelssvc.OptionConstraint{"thinkingLevel": {Values: []any{"medium", "high"}}}},
	})
	interLevels := textBounds.Intersection.Options["thinkingLevel"].Values
	if len(interLevels) != 1 || interLevels[0] != "high" {
		t.Fatalf("always-thinking intersection must be [high] without synthetic off, got %#v", interLevels)
	}
}

func TestP3_MB_ChannelDefaultsConflictDetailsImportAndGroupOrder(t *testing.T) {
	db := testdb.OpenTestDB(t)
	svc := mustNewTestService(t, db, Deps{
		ActiveChannelModelTasks: func(_ *gorm.DB, _ []string) (int64, error) { return 2, nil },
	})

	// 1. 无密钥新建渠道默认 enabled=false。
	noKey, err := svc.AdminCreateChannel(testAdmin(), channelssvc.AdminChannelCreateInput{
		Name: "无密钥渠道", BaseURL: "https://api.nokey.example", APIFormat: channelssvc.ChannelAPIFormatOpenAI,
	})
	if err != nil {
		t.Fatalf("create no-key channel: %v", err)
	}
	if noKey.Enabled {
		t.Fatalf("channel created without APIKey must default to enabled=false")
	}

	// 2. 删渠道与删渠道模型均返回 409 conflict 并同时携带 blockingLogicalModels 与 activeTaskCount。
	repo := channelsrepository.NewStore(db)
	cm := channelsdto.ChannelModel{
		ChannelID: noKey.ID, ModelKey: "m-busy", ProviderModelKey: "m-busy", DisplayName: "Busy",
		Capability: "audio", Protocol: "openai-audio", Enabled: true, PriceCurrency: "credits", BillingMode: "fixed_request",
		PriceTiers: []channelsdto.ChannelModelPriceTier{
			{SelectorKey: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 100, Enabled: true, PriceConfigured: true,
				CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 50}},
		},
	}
	if err := repo.SaveChannelModelWithPriceTiers(&cm); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveAdminLogicalModel(testAdmin(), "", channelssvc.LogicalModelRequest{
		Code: "lm-busy", Name: "占用模型", Capability: "audio", Enabled: false, PricePolicy: "channel",
		CapabilitySpec: channelssvc.CapabilitySpec{Version: 1, Capability: "audio", Operations: []string{"text_to_audio"}},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: cm.ID, Enabled: true, Priority: 10, Weight: 100}},
	}); err != nil {
		t.Fatalf("create logical model: %v", err)
	}
	assert409WithBoth := func(name string, err error) {
		t.Helper()
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || kernel.StatusForReason(appErr.Reason) != http.StatusConflict {
			t.Fatalf("%s: expected 409 conflict, got %v", name, err)
		}
		if appErr.Details == nil || appErr.Details["blockingLogicalModels"] == nil || appErr.Details["activeTaskCount"] != int64(2) {
			t.Fatalf("%s: expected both blockingLogicalModels and activeTaskCount=2, got %#v", name, appErr.Details)
		}
	}
	assert409WithBoth("AdminDeleteChannel", svc.AdminDeleteChannel(testAdmin(), noKey.ID))
	_, delModelErr := svc.DeleteAdminChannelModels(testAdmin(), noKey.ID, []string{cm.ID}, func(_ *gorm.DB, _ []string) (int64, error) { return 2, nil })
	assert409WithBoth("DeleteAdminChannelModels", delModelErr)

	// 3. 分组顺序遇到损坏 JSON 时返回错误，不再静默吞错返回空对象。
	if err := repo.SaveModelGroupOrderRaw(string(settingsdto.SettingKeyModelGroupOrder), []byte("{corrupted"), kernel.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdminModelGroupOrder(testAdmin()); err == nil {
		t.Fatal("AdminModelGroupOrder must return error on corrupted JSON instead of swallowing it")
	}

	// 4. 刷新渠道模型缓存（如导入/启停模型）不得篡改 model_channels.updated_at，
	// 保证在渠道编辑抽屉内先导入模型再保存渠道配置不会误触发 409 乐观锁冲突。
	beforeRefresh, found, err := repo.GetModelChannel(noKey.ID)
	if err != nil || !found {
		t.Fatalf("load channel before refresh: found=%v err=%v", found, err)
	}
	if err := channelssvc.RefreshChannelModelsCache(db, noKey.ID); err != nil {
		t.Fatalf("RefreshChannelModelsCache failed: %v", err)
	}
	newRemark := "导入模型后保存渠道"
	if _, err := svc.AdminUpdateChannel(testAdmin(), noKey.ID, channelssvc.AdminChannelUpdateInput{
		ExpectedUpdatedAt: beforeRefresh.UpdatedAt,
		Remark:            &newRemark,
	}); err != nil {
		t.Fatalf("AdminUpdateChannel after RefreshChannelModelsCache must not 409: %v", err)
	}
}
