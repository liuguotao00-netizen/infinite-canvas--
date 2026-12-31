package application

import (
	"encoding/json"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"strings"
	"testing"

	"gorm.io/gorm"

	channelsmod "mfncanvas/internal/modules/channels"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/shared/protocol"
)

func TestS6DeleteChannelBlockedByActiveLogicalModelReturns409AndSoftDeletesTiers(t *testing.T) {
	db := testdb.OpenTestDB(t)
	repo := channelsrepository.NewStore(db)
	svc := mustNewTestService(t, db, Deps{AppendAudit: func(*gorm.DB, string, string, string, string, string, map[string]any) error { return nil }})
	admin := testAdmin()

	ch, err := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name: "受保护渠道", BaseURL: "https://api.protected.example", APIKey: "sk-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	cm := channelsdto.ChannelModel{
		ChannelID: ch.ID, ModelKey: "tts-1", ProviderModelKey: "tts-1", DisplayName: "TTS",
		Capability: "audio", Protocol: "openai-audio", Enabled: true, PriceConfigured: true,
		PriceCurrency: "credits", BillingMode: "fixed_request", PriceVersion: 1,
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "tier-soft-del-1", SelectorKey: "{}", BillingMode: "fixed_request",
			UnitPriceMicrocredits: 1000, Enabled: true, PriceConfigured: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500},
		}},
	}
	if err := repo.SaveChannelModelWithPriceTiers(&cm); err != nil {
		t.Fatal(err)
	}
	logical, err := svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code: "audio-bound", Name: "绑定音频模型", Capability: "audio", Enabled: true,
		PricePolicy: "channel", BillingMode: "fixed_request",
		CapabilitySpec: channelssvc.CapabilitySpec{Version: 1, Capability: "audio"},
		DefaultOptions: map[string]any{},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: cm.ID, Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatalf("create logical model: %v", err)
	}

	// 1. 被活跃逻辑模型引用时删除渠道必须返回 409 Conflict 并列出阻塞逻辑模型。
	delErr := svc.AdminDeleteChannel(admin, ch.ID)
	if delErr == nil {
		t.Fatal("expected 409 conflict when channel is referenced by active logical model")
	}
	var appErr *kernel.AppError
	if !errors.As(delErr, &appErr) || appErr.Status != http.StatusConflict || appErr.Reason != kernel.ReasonConflict {
		t.Fatalf("expected 409 conflict AppError, got %#v (%v)", appErr, delErr)
	}
	if !strings.Contains(appErr.Message, "audio-bound") {
		t.Fatalf("expected error message to list blocking logical model code, got %q", appErr.Message)
	}

	// 2. 归档逻辑模型解除引用后，删除渠道成功且价档走软删（Unscoped 仍可查到 deleted_at 非空）。
	if err := svc.DeleteAdminLogicalModel(admin, logical.ID, func(*gorm.DB, string) (int64, error) { return 0, nil }); err != nil {
		t.Fatalf("archive logical model: %v", err)
	}
	if err := svc.AdminDeleteChannel(admin, ch.ID); err != nil {
		t.Fatalf("delete unreferenced channel should succeed: %v", err)
	}
	var activeTierCount int64
	if err := db.Model(&channelsmodel.ChannelModelPriceTier{}).Where("id = ?", "tier-soft-del-1").Count(&activeTierCount).Error; err != nil {
		t.Fatal(err)
	}
	if activeTierCount != 0 {
		t.Fatalf("expected soft-deleted price tier hidden from default query, count=%d", activeTierCount)
	}
	var softDeletedTier channelsmodel.ChannelModelPriceTier
	if err := db.Unscoped().Where("id = ?", "tier-soft-del-1").First(&softDeletedTier).Error; err != nil {
		t.Fatalf("expected price tier to be soft-deleted (not hard deleted), got %v", err)
	}
	if !softDeletedTier.DeletedAt.Valid {
		t.Fatalf("expected deleted_at to be set on soft-deleted price tier")
	}
}

func TestS6UpdateChannelBaseURLUploadAPIKeyBlockedAndDefaultPortNormalized(t *testing.T) {
	db := testdb.OpenTestDB(t)
	svc := mustNewTestService(t, db, Deps{AppendAudit: func(*gorm.DB, string, string, string, string, string, map[string]any) error { return nil }})
	admin := testAdmin()

	// 验证默认端口归一化
	if !channelssvc.SameChannelBaseURL("https://api.example.com:443/v1/", "https://api.example.com/v1") {
		t.Fatal("https :443 should match default https port")
	}
	if !channelssvc.SameChannelBaseURL("http://api.example.com:80/v1", "http://api.example.com/v1/") {
		t.Fatal("http :80 should match default http port")
	}
	if channelssvc.SameChannelBaseURL("https://api.example.com:8443/v1", "https://api.example.com/v1") {
		t.Fatal("non-default port :8443 must not match default https port")
	}

	created, err := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name: "上传密钥渠道", BaseURL: "https://api.example.com/v1", APIKey: "sk-1", UploadAPIKey: "up-secret-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 仅加默认端口 :443 视为同地址，允许保留原有密钥。
	sameWithPort := "https://api.example.com:443/v1/"
	updatedSame, err := svc.AdminUpdateChannel(admin, created.ID, channelssvc.AdminChannelUpdateInput{
		ExpectedUpdatedAt: created.UpdatedAt,
		BaseURL:           &sameWithPort,
	})
	if err != nil {
		t.Fatalf("same host with default :443 should not reject: %v", err)
	}
	if !updatedSame.HasAPIKey || !updatedSame.HasUploadAPIKey {
		t.Fatalf("expected secrets preserved when baseUrl canonical matches: %#v", updatedSame)
	}

	// 改 baseUrl 时重填了 apiKey 但不填也不清空 uploadApiKey -> 必须返回 400 显式拦截（禁静默清空）。
	newBase := "https://api.other.example/v1"
	newKey := "sk-new"
	_, err = svc.AdminUpdateChannel(admin, created.ID, channelssvc.AdminChannelUpdateInput{
		ExpectedUpdatedAt: updatedSame.UpdatedAt,
		BaseURL:           &newBase,
		APIKey:            &newKey,
	})
	if err == nil {
		t.Fatal("expected 400 when changing baseUrl without updating or clearing uploadApiKey")
	}
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 BadRequest, got %#v (%v)", appErr, err)
	}
	if !strings.Contains(appErr.Message, "Upload API Key") {
		t.Fatalf("expected Upload API Key message, got %q", appErr.Message)
	}
}

func TestS6ImportChannelsCrossEnvReleaseFallbackWarningsRemarkPreservedAndSingleInvalidate(t *testing.T) {
	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	protoID := audioProtocolID(t, registry)
	catalog := &channelsmod.Catalog[channelssvc.RouteSnapshot]{}
	svc := mustNewTestService(t, db, Deps{
		Catalog:          catalog,
		ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		AppendAudit:      func(*gorm.DB, string, string, string, string, string, map[string]any) error { return nil },
	})
	admin := testAdmin()

	// 先建目标环境已有渠道并带备注，验证导入空 remark 时不清空目标备注。
	existing, err := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name: "跨环境渠道", BaseURL: "https://api.cross.example", Remark: "保留目标备注",
	})
	if err != nil {
		t.Fatal(err)
	}
	// 预热 Catalog 并记录导入前代次，验证整批导入后仅失效一次。
	_, err = catalog.Get(func() (*channelssvc.RouteSnapshot, error) {
		return &channelssvc.RouteSnapshot{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	genBefore := catalog.Generation()

	payload := channelssvc.AdminChannelExportPayload{
		Format:  channelssvc.AdminChannelExportFormat,
		Version: channelssvc.AdminChannelExportVersion,
		Channels: []channelssvc.AdminChannelExportItem{
			{
				Name:      "跨环境渠道",
				APIFormat: channelssvc.ChannelAPIFormatOpenAI,
				BaseURL:   "https://api.cross.example",
				Timeout:   600,
				Remark:    "", // 空备注不得清空目标备注
				Models: []channelssvc.AdminChannelModelSaveInput{
					{
						ModelKey: "tts-fallback", DisplayName: "回退测试", Capability: "audio",
						Protocol: protoID, ProtocolRelease: "deadbeef00000000000000000000000000000000000000000000000000000000",
						Enabled: true, BillingMode: "fixed_request", PriceCurrency: "credits",
						PriceTiers: []channelssvc.AdminChannelModelPriceTierInput{{
							Name: "默认", BillingMode: "fixed_request", UnitPriceMicrocredits: 1000,
							Enabled: true, PriceConfigured: true,
							CostPricing: &pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 400},
						}},
					},
					{
						ModelKey: "missing-proto-model", DisplayName: "缺失协议", Capability: "audio",
						Protocol: "non-existent-protocol-id", ProtocolRelease: "deadbeef",
						Enabled: false, BillingMode: "fixed_request", PriceCurrency: "credits",
					},
				},
			},
		},
	}

	res, err := svc.AdminImportChannels(admin, payload)
	if err != nil {
		t.Fatalf("AdminImportChannels: %v", err)
	}
	if res.SavedModels != 1 {
		t.Fatalf("expected 1 saved model (fallback succeeded), got %d; errors=%v warnings=%v", res.SavedModels, res.Errors, res.Warnings)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "已自动回退绑定至当前版本") {
		t.Fatalf("expected 1 fallback warning, got %#v", res.Warnings)
	}
	if len(res.Errors) != 1 || !strings.Contains(res.Errors[0], "missing-proto-model") {
		t.Fatalf("expected 1 error for missing protocol ID, got %#v", res.Errors)
	}
	// 验证目标环境备注未被空 remark 清空。
	reloaded, found, err := channelsrepository.NewStore(db).GetModelChannel(existing.ID)
	if err != nil || !found {
		t.Fatalf("reload channel: found=%v err=%v", found, err)
	}
	if reloaded.Remark != "保留目标备注" {
		t.Fatalf("expected remark preserved, got %q", reloaded.Remark)
	}
	// 验证整批导入合并触发且仅触发 1 次 InvalidateCatalog。
	if delta := catalog.Generation() - genBefore; delta != 1 {
		t.Fatalf("expected exactly 1 catalog invalidation for batch import, got %d", delta)
	}
}

func TestS6BuildAdminLogicalModelBrokenRoutePreservesHealthyBackups(t *testing.T) {
	healthyModel := channelsdto.ChannelModel{
		ID: "cm-healthy", ChannelID: "ch-1", ModelKey: "tts-ok", DisplayName: "健康模型",
		Capability: "audio", Protocol: "openai-audio", Enabled: true, PriceConfigured: true,
		BillingMode: "fixed_request",
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "t1", SelectorKey: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 1000,
			Enabled: true, PriceConfigured: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500},
		}},
	}
	graph := &channelsrepository.LogicalModelGraph{
		Revision: &channelsdto.LogicalModelRevision{
			ID:                 "rev-1",
			Version:            1,
			CapabilitySpecJSON: `{"version":1,"capability":"audio"}`,
			DefaultOptionsJSON: `{}`,
		},
		Routes: []channelsdto.LogicalModelRoute{
			{ID: "r-broken", ChannelModelID: "cm-deleted", Enabled: true, Priority: 200, Weight: 100},
			{ID: "r-healthy", ChannelModelID: "cm-healthy", Enabled: true, Priority: 100, Weight: 100},
		},
		ChannelModels: []channelsdto.ChannelModel{healthyModel},
	}
	sysChannels := map[string]channelsdto.ModelChannel{
		"ch-1": {ID: "ch-1", Name: "主渠道", Enabled: true},
	}
	adminView, err := channelssvc.BuildAdminLogicalModel(channelsdto.LogicalModel{
		ID: "lm-1", Code: "audio-ha", Name: "高可用音频", Capability: "audio", Enabled: true, PricePolicy: "channel",
	}, graph, sysChannels)
	if err != nil {
		t.Fatalf("BuildAdminLogicalModel should tolerate broken route, got err: %v", err)
	}
	if len(adminView.Routes) != 2 {
		t.Fatalf("expected 2 routes (1 broken + 1 healthy), got %d", len(adminView.Routes))
	}
	if !adminView.Routes[0].Broken || adminView.Routes[0].Available {
		t.Fatalf("expected route 0 broken and unavailable, got %#v", adminView.Routes[0])
	}
	if adminView.Routes[1].Broken || !adminView.Routes[1].Available {
		t.Fatalf("expected route 1 healthy and available, got %#v", adminView.Routes[1])
	}
	if !adminView.Available {
		t.Fatalf("logical model should remain available via healthy backup route, configErr=%q availErr=%q", adminView.ConfigurationError, adminView.AvailabilityError)
	}
}

func TestS6Video720pTierPreviewAndValidationConsistentAndTextThinkingOffImplicit(t *testing.T) {
	db := testdb.OpenTestDB(t)
	repo := channelsrepository.NewStore(db)
	svc := mustNewTestService(t, db, Deps{AppendAudit: func(*gorm.DB, string, string, string, string, string, map[string]any) error { return nil }})
	admin := testAdmin()

	ch, err := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name: "视频渠道", BaseURL: "https://api.video.example", APIKey: "sk-v",
	})
	if err != nil {
		t.Fatal(err)
	}
	// 视频渠道模型能力声明含 720p 和 1080p，但价档仅配置了 720p。
	videoCapJSON := `{"version":1,"video":{"operations":["t2v"],"ratios":["16:9"],"resolutions":["720p","1080p"],"duration":{"selection":"enum","values":[5],"default":5}}}`
	videoCM := channelsdto.ChannelModel{
		ChannelID: ch.ID, ModelKey: "v-720-only", ProviderModelKey: "v-720-only", DisplayName: "仅720p视频",
		Capability: "video", Protocol: "openai-video", Enabled: true, PriceConfigured: true,
		PriceCurrency: "credits", BillingMode: "per_second", PriceVersion: 1,
		CapabilityConfig: json.RawMessage(videoCapJSON),
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "tier-v-720", SelectorKey: `{"vquality":"720p"}`, SelectorJSON: `{"vquality":"720p"}`,
			Selector: map[string]string{"vquality": "720p"}, BillingMode: "per_second",
			UnitPriceMicrocredits: 1000, Enabled: true, PriceConfigured: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500},
		}},
	}
	if err := repo.SaveChannelModelWithPriceTiers(&videoCM); err != nil {
		t.Fatal(err)
	}

	// 1. 预览接口与 LogicalCapabilityBounds 一致仅允许 720p。
	preview, err := svc.PreviewLogicalModelCapability(admin, channelssvc.LogicalCapabilityPreviewRequest{
		Capability: "video",
		Routes:     []channelssvc.LogicalRouteRequest{{ChannelModelID: videoCM.ID, Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatalf("PreviewLogicalModelCapability: %v", err)
	}
	vq := preview.Union.Options["vquality"]
	if len(vq.Values) != 1 || vq.Values[0] != "720p" {
		t.Fatalf("expected preview union vquality=[720p], got %#v", vq.Values)
	}

	// 2. 保存提交 1080p 必须被 400 拒绝，仅提交 720p 保存成功。
	_, err = svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code: "video-720-check", Name: "视频720校验", Capability: "video", Enabled: true,
		PricePolicy: "channel", BillingMode: "fixed_request",
		CapabilitySpec: channelssvc.CapabilitySpec{
			Version: 1, Capability: "video", Operations: []string{"t2v"},
			Options: map[string]channelssvc.OptionConstraint{
				"size":         {Values: []any{"16:9"}},
				"vquality":     {Values: []any{"720p", "1080p"}},
				"videoSeconds": {Values: []any{5}},
			},
		},
		DefaultOptions: map[string]any{"size": "16:9", "vquality": "720p", "videoSeconds": 5},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: videoCM.ID, Enabled: true, Priority: 100, Weight: 100}},
	})
	if err == nil {
		t.Fatal("expected 1080p to be rejected when only 720p price tier is configured")
	}

	saved720, err := svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code: "video-720-check", Name: "视频720校验", Capability: "video", Enabled: true,
		PricePolicy: "channel", BillingMode: "fixed_request",
		CapabilitySpec: channelssvc.CapabilitySpec{
			Version: 1, Capability: "video", Operations: []string{"t2v"},
			Options: map[string]channelssvc.OptionConstraint{
				"size":         {Values: []any{"16:9"}},
				"vquality":     {Values: []any{"720p"}},
				"videoSeconds": {Values: []any{5}},
			},
		},
		DefaultOptions: map[string]any{"size": "16:9", "vquality": "720p", "videoSeconds": 5},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: videoCM.ID, Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatalf("expected 720p-only logical model to save, got %v", err)
	}
	if saved720.Code != "video-720-check" {
		t.Fatalf("unexpected saved code: %q", saved720.Code)
	}

	// 3. 文本 thinkingLevel 隐式支持 "off"。
	bounds := channelssvc.LogicalCapabilityBounds([]channelssvc.CapabilitySpec{
		{Version: 1, Capability: "text", Options: map[string]channelssvc.OptionConstraint{"thinkingLevel": {Values: []any{"low", "high"}}}},
		{Version: 1, Capability: "text", Options: map[string]channelssvc.OptionConstraint{}},
	})
	gotUnion := bounds.Union.Options["thinkingLevel"].Values
	gotInter := bounds.Intersection.Options["thinkingLevel"].Values
	if len(gotUnion) != 3 || gotUnion[0] != "off" || gotUnion[1] != "low" || gotUnion[2] != "high" {
		t.Fatalf("expected text thinkingLevel union=[off low high], got %#v", gotUnion)
	}
	if len(gotInter) != 1 || gotInter[0] != "off" {
		t.Fatalf("expected text thinkingLevel intersection=[off], got %#v", gotInter)
	}
}

func TestS6DisableBrokenLogicalModelAllowedAndImageParameterDisabledRoundTrip(t *testing.T) {
	db := testdb.OpenTestDB(t)
	repo := channelsrepository.NewStore(db)
	svc := mustNewTestService(t, db, Deps{AppendAudit: func(*gorm.DB, string, string, string, string, string, map[string]any) error { return nil }})
	admin := testAdmin()

	ch, err := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name: "图片渠道", BaseURL: "https://api.img.example", APIKey: "sk-img",
	})
	if err != nil {
		t.Fatal(err)
	}
	enabledTrue := true
	imgCap := channelssvc.ModelCapabilityConfig{
		Version: 1,
		Image: &channelssvc.ImageCapabilityConfig{
			MaxOutputs: 1,
			Size:       channelssvc.ImageSizeConfig{Parameter: "size", Values: []string{"1:1", "16:9"}, Default: "1:1"},
			Parameters: []channelssvc.ImageProtocolParameter{
				{Name: "size", Label: "比例", Type: "string", Values: []any{"1:1", "16:9"}, Default: "1:1", Enabled: &enabledTrue},
				{Name: "seed", Label: "随机种子", Type: "integer", Enabled: &enabledTrue},
			},
		},
	}
	capBytes, _ := json.Marshal(imgCap)
	imgCM := channelsdto.ChannelModel{
		ChannelID: ch.ID, ModelKey: "img-1", ProviderModelKey: "img-1", DisplayName: "图片模型",
		Capability: "image", Protocol: "openai-image", Enabled: true, PriceConfigured: true,
		PriceCurrency: "credits", BillingMode: "fixed_request", PriceVersion: 1,
		CapabilityConfig: json.RawMessage(capBytes),
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "tier-img-1", SelectorKey: "{}", BillingMode: "fixed_request",
			UnitPriceMicrocredits: 1000, Enabled: true, PriceConfigured: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500},
		}},
	}
	if err := repo.SaveChannelModelWithPriceTiers(&imgCM); err != nil {
		t.Fatal(err)
	}

	// 1. 关闭图片参数 seed 后保存，再重读必须仍然关闭（Enabled=false 且不在 Options 中）。
	disabledFalse := false
	savedImg, err := svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code: "img-param-close", Name: "图片关闭参数测试", Capability: "image", Enabled: true,
		PricePolicy: "channel", BillingMode: "fixed_request",
		CapabilitySpec: channelssvc.CapabilitySpec{
			Version: 1, Capability: "image",
			Options: map[string]channelssvc.OptionConstraint{
				"size": {Values: []any{"1:1", "16:9"}},
			},
			ImageParameters: []protocol.ImageParameter{
				{Name: "size", Label: "比例", Type: "string", Values: []any{"1:1", "16:9"}, Default: "1:1", Enabled: &enabledTrue},
				{Name: "seed", Label: "随机种子", Type: "integer", Enabled: &disabledFalse},
			},
		},
		DefaultOptions: map[string]any{"size": "1:1"},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: imgCM.ID, Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatalf("save image logical model with disabled param: %v", err)
	}
	list, err := svc.AdminLogicalModels(admin)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded *channelssvc.AdminLogicalModel
	for i := range list {
		if list[i].ID == savedImg.ID {
			reloaded = &list[i]
			break
		}
	}
	if reloaded == nil {
		t.Fatal("reloaded logical model not found")
	}
	if _, exists := reloaded.CapabilitySpec.Options["seed"]; exists {
		t.Fatalf("closed image parameter 'seed' must not appear in Options after reload: %#v", reloaded.CapabilitySpec.Options)
	}
	foundSeed := false
	for _, p := range reloaded.CapabilitySpec.ImageParameters {
		if p.Name == "seed" {
			foundSeed = true
			if p.IsEnabled() {
				t.Fatalf("closed image parameter 'seed' must remain disabled after reload: %#v", p)
			}
		}
	}
	if !foundSeed {
		t.Fatalf("expected 'seed' parameter preserved as disabled in ImageParameters: %#v", reloaded.CapabilitySpec.ImageParameters)
	}

	// 2. 停用（enabled=false）损坏逻辑模型（路由引用已缺失渠道模型）必须放行保存！
	disabledSaved, err := svc.SaveAdminLogicalModel(admin, savedImg.ID, channelssvc.LogicalModelRequest{
		Code: "img-param-close", Name: "图片关闭参数测试", Capability: "image", Enabled: false,
		PricePolicy: "channel", BillingMode: "fixed_request",
		CapabilitySpec: channelssvc.CapabilitySpec{
			Version: 1, Capability: "image",
			Options: map[string]channelssvc.OptionConstraint{"size": {Values: []any{"4:3"}}}, // 越界也应允许停用保存
		},
		DefaultOptions: map[string]any{"size": "4:3"},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: "non-existent-cm-id", Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatalf("disabling broken logical model (enabled=false) must succeed, got %v", err)
	}
	if disabledSaved.Enabled {
		t.Fatal("expected disabled logical model to have enabled=false")
	}
}

func TestS6QuoteReferenceVideoUnbilledUsesBusinessSecondsNotTokens(t *testing.T) {
	quoted := &ModelPriceQuoteResult{
		BillingMode:          billingModeToken,
		Quantity:             120000, // Token 数量
		BusinessQuantity:     5,      // 实际生成秒数
		ReferenceVideoBilled: false,
	}
	intent := channelssvc.ModelRequestIntent{
		Capability: "video",
		Inputs:     map[string]int{"video": 1},
	}
	ref := quoteReferenceVideoFromIntent(quoted, intent)
	if ref == nil {
		t.Fatal("expected non-nil QuoteReferenceVideo")
	}
	if ref.GeneratedSeconds != 5 {
		t.Fatalf("expected GeneratedSeconds=5 (BusinessQuantity), got %d (must not use token count 120000)", ref.GeneratedSeconds)
	}
}
