package application

import (
	"encoding/json"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	channelsmod "mfncanvas/internal/modules/channels"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
	mediaconfig "mfncanvas/internal/shared/mediaconfig"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/shared/protocol"
)

func TestAdminSingleChannelCRUDOptimisticLockSoftDeleteAndDuplicate(t *testing.T) {
	db := testdb.OpenTestDB(t)
	registry := testRegistry(t)
	audioProto := audioProtocolID(t, registry)
	svc := mustNewTestService(t, db, Deps{
		ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		AppendAudit:      audit.AppendAdminAudit,
	})
	admin := testAdmin()

	// 1. 单条新建渠道（自动 UUID、加密密钥、脱敏回显、写审计）。
	ch1, err := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name:           "主渠道",
		APIFormat:      "openai",
		BaseURL:        "https://api.primary.example/v1/",
		APIKey:         "sk-primary-secret",
		UploadAPIKey:   "sk-upload-secret",
		BridgeID:       "bridge-1",
		Timeout:        120,
		Remark:         "主线",
		MediaTransport: &mediaconfig.ReferenceMediaTransport{Image: "url"},
	})
	if err != nil {
		t.Fatalf("create ch1: %v", err)
	}
	if ch1.ID == "" || ch1.APIKey != "" || !ch1.HasAPIKey || !ch1.HasUploadAPIKey || ch1.BridgeID != "bridge-1" {
		t.Fatalf("unexpected created ch1: %#v", ch1)
	}
	if ch1.BaseURL != "https://api.primary.example/v1" {
		t.Fatalf("baseUrl should be trimmed: %q", ch1.BaseURL)
	}

	// 新建第二条渠道确保单条软删绝不影响它。
	ch2, err := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name:    "备渠道",
		BaseURL: "https://api.backup.example",
		APIKey:  "sk-backup-secret",
	})
	if err != nil {
		t.Fatalf("create ch2: %v", err)
	}

	// 2. PATCH 同 baseUrl 且留空密钥时：保留原密钥与 bridgeId。
	newName := "主渠道-已改名"
	updated, err := svc.AdminUpdateChannel(admin, ch1.ID, channelssvc.AdminChannelUpdateInput{
		ExpectedUpdatedAt: ch1.UpdatedAt,
		Name:              &newName,
	})
	if err != nil {
		t.Fatalf("patch same baseUrl: %v", err)
	}
	if updated.Name != newName || !updated.HasAPIKey || updated.BridgeID != "bridge-1" {
		t.Fatalf("unexpected updated ch1: %#v", updated)
	}
	stored, found, err := channelsrepository.NewStore(db).GetModelChannel(ch1.ID)
	if err != nil || !found || stored.APIKey != "sk-primary-secret" || stored.BridgeID != "bridge-1" {
		t.Fatalf("stored ch1 after patch = %#v err=%v", stored, err)
	}

	// 3. PATCH 过期 expectedUpdatedAt 必须返回 409 Conflict（reason=conflict）。
	staleName := "冲突写入"
	_, err = svc.AdminUpdateChannel(admin, ch1.ID, channelssvc.AdminChannelUpdateInput{
		ExpectedUpdatedAt: ch1.UpdatedAt,
		Name:              &staleName,
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonConflict || kernel.StatusForReason(appErr.Reason) != http.StatusConflict {
		t.Fatalf("stale expectedUpdatedAt must return 409 conflict, got %v", err)
	}

	// 4. 修改 baseUrl 时严禁隐式沿用旧密钥，必须提供新密钥或显式清空。
	newURL := "https://evil.example/v1"
	if _, err := svc.AdminUpdateChannel(admin, ch1.ID, channelssvc.AdminChannelUpdateInput{
		ExpectedUpdatedAt: updated.UpdatedAt,
		BaseURL:           &newURL,
	}); err == nil {
		t.Fatal("changing baseUrl without new key or clearApiKey must be rejected")
	}
	newKey := "sk-new-host-key"
	if _, err := svc.AdminUpdateChannel(admin, ch1.ID, channelssvc.AdminChannelUpdateInput{
		ExpectedUpdatedAt: updated.UpdatedAt,
		BaseURL:           &newURL,
		APIKey:            &newKey,
	}); err == nil {
		t.Fatal("changing baseUrl without new uploadApiKey or clearUploadApiKey must be rejected")
	}
	updated, err = svc.AdminUpdateChannel(admin, ch1.ID, channelssvc.AdminChannelUpdateInput{
		ExpectedUpdatedAt: updated.UpdatedAt,
		BaseURL:           &newURL,
		APIKey:            &newKey,
		ClearUploadAPIKey: true,
	})
	if err != nil {
		t.Fatalf("changing baseUrl with explicit new apiKey and clearUploadApiKey should succeed: %v", err)
	}
	stored, _, _ = channelsrepository.NewStore(db).GetModelChannel(ch1.ID)
	if stored.APIKey != newKey || stored.UploadAPIKey != "" {
		t.Fatalf("after baseUrl change, apiKey should be new and uploadApiKey cleared: %#v", stored)
	}

	// 5. 给 ch1 和 ch2 各挂一个渠道模型，测试深拷贝克隆与单条软删隔离。
	modelInput := channelssvc.AdminChannelModelSaveInput{
		ModelKey: "tts-clone", ProviderModelKey: "tts-clone", DisplayName: "克隆测试语音",
		Capability: "audio", Protocol: audioProto, Enabled: true,
		BillingMode: "fixed_request", PriceCurrency: "credits",
		PriceTiers: []channelssvc.AdminChannelModelPriceTierInput{{
			Name: "默认", BillingMode: "fixed_request", UnitPriceMicrocredits: 2000,
			Enabled: true, PriceConfigured: true,
		}},
	}
	if _, err := svc.AdminCreateChannelModel(admin, ch1.ID, modelInput); err != nil {
		t.Fatalf("create ch1 model: %v", err)
	}
	if _, err := svc.AdminCreateChannelModel(admin, ch2.ID, modelInput); err != nil {
		t.Fatalf("create ch2 model: %v", err)
	}

	dup, err := svc.AdminDuplicateChannel(admin, ch1.ID)
	if err != nil {
		t.Fatalf("duplicate ch1: %v", err)
	}
	if dup.ID == ch1.ID || !strings.HasSuffix(dup.Name, "副本") || dup.HasAPIKey || dup.Enabled || dup.InventoryModelCount != 1 {
		t.Fatalf("unexpected duplicated channel: %#v", dup)
	}
	dupModels, err := channelsrepository.NewStore(db).ListChannelModelsByChannelID(dup.ID)
	if err != nil || len(dupModels) != 1 {
		t.Fatalf("duplicated channel models = %#v err=%v", dupModels, err)
	}
	if err := channelsrepository.NewStore(db).AttachChannelModelPriceTiers(&dupModels[0]); err != nil || len(dupModels[0].PriceTiers) != 1 || dupModels[0].PriceTiers[0].UnitPriceMicrocredits != 2000 {
		t.Fatalf("duplicated tiers = %#v err=%v", dupModels[0].PriceTiers, err)
	}

	// 6. 单条软删 ch1：必须清空密文列并仅软删 ch1 旗下模型，ch2 及 dup 完整保留！
	if err := svc.AdminDeleteChannel(admin, ch1.ID); err != nil {
		t.Fatalf("delete ch1: %v", err)
	}
	var rawDeleted channelsmodel.ModelChannel
	if err := db.Unscoped().Where("id = ?", ch1.ID).First(&rawDeleted).Error; err != nil {
		t.Fatalf("unscoped query deleted ch1: %v", err)
	}
	var remainingKeys int64
	if err := db.Model(&channelsmodel.ChannelAPIKey{}).Where("channel_id = ?", ch1.ID).Count(&remainingKeys).Error; err != nil {
		t.Fatalf("count remaining channel_api_keys: %v", err)
	}
	if remainingKeys != 0 || rawDeleted.UploadAPIKey != "" || !rawDeleted.DeletedAt.Valid {
		t.Fatalf("soft deleted channel must clear secrets and set deleted_at: remainingKeys=%d row=%#v", remainingKeys, rawDeleted)
	}
	ch1Models, _ := channelsrepository.NewStore(db).ListChannelModelsByChannelID(ch1.ID)
	ch2Models, _ := channelsrepository.NewStore(db).ListChannelModelsByChannelID(ch2.ID)
	if len(ch1Models) != 0 || len(ch2Models) != 1 {
		t.Fatalf("soft delete must isolate models: ch1=%d ch2=%d", len(ch1Models), len(ch2Models))
	}

	// 7. 无密钥导出与安全增量导入（绝不清空未提及渠道）。
	exported, err := svc.AdminExportChannels(admin, []string{ch2.ID})
	if err != nil {
		t.Fatalf("export channels: %v", err)
	}
	rawExport, _ := json.Marshal(exported)
	if strings.Contains(string(rawExport), "sk-backup-secret") {
		t.Fatalf("export leaked apiKey: %s", rawExport)
	}
	if len(exported.Channels) != 1 || len(exported.Channels[0].Models) != 1 {
		t.Fatalf("unexpected export: %#v", exported)
	}
	// 修改导出包新增一个新渠道并导入，原有 ch2 和 dup 都必须保留。
	exported.Channels[0].Name = "导入新渠道"
	importRes, err := svc.AdminImportChannels(admin, *exported)
	if err != nil {
		t.Fatalf("import channels: %v", err)
	}
	if len(importRes.CreatedChannels) != 1 || importRes.SavedModels != 1 || len(importRes.Errors) != 0 {
		t.Fatalf("unexpected import result: %#v", importRes)
	}
	listed, err := svc.AdminListChannels(admin)
	if err != nil {
		t.Fatalf("list channels: %v", err)
	}
	if len(listed) != 3 { // ch2 + dup + 导入新渠道
		t.Fatalf("incremental import must preserve untouched channels, got %d: %#v", len(listed), listed)
	}
}

func TestModelCatalogPricingConversionTokenRulesAvailabilityAndGroupOrder(t *testing.T) {
	db := testdb.OpenTestDB(t)
	health := &channelsmod.Health{}
	var healthCalls atomic.Int32
	now := time.Now().UTC()

	svc := mustNewTestService(t, db, Deps{
		Health: health,
		GroupPricing: func(_ *gorm.DB, _ string, currency, _ string) (GroupPricing, error) {
			// USD 汇率 2.0 积分/USD，用户组倍率 1.5x（15000 BPS） => 总倍率 3.0x。
			if currency == "USD" {
				return GroupPricing{GroupCode: "vip", Currency: "USD", RateMicrocredits: 2 * creditsScale, MultiplierBPS: 15_000}, nil
			}
			return GroupPricing{GroupCode: "vip", Currency: currency, RateMicrocredits: creditsScale, MultiplierBPS: 15_000}, nil
		},
		ModelHealthAggregates: func(from, to time.Time, channelIDs []string) ([]channelsmod.HealthAggregate, error) {
			healthCalls.Add(1)
			lastCalled := now.Add(-time.Minute)
			// text-1: 12 条样本（10 成功 2 失败，近 10 次时间正序最右侧为最新失败），样本数 >= 10 -> ready
			// img-1: 3 条样本 -> insufficient
			return []channelsmod.HealthAggregate{
				{
					ChannelID:     channelIDs[0],
					Model:         "text-1",
					Requests24h:   12,
					Succeeded24h:  10,
					Failed24h:     2,
					Requests7d:    12,
					Succeeded7d:   10,
					RecentResults: []bool{true, true, true, true, false, true, true, true, true, false},
					LastCalledAt:  &lastCalled,
				},
				{
					ChannelID:     channelIDs[0],
					Model:         "img-1",
					Requests24h:   3,
					Succeeded24h:  3,
					Requests7d:    3,
					Succeeded7d:   3,
					RecentResults: []bool{true, true, true},
					LastCalledAt:  &lastCalled,
				},
			}, nil
		},
		ModelHealthDailyAggregates: func(from, to time.Time, channelIDs []string) ([]channelsmod.DailyAggregate, error) {
			today := now.Format("2006-01-02")
			return []channelsmod.DailyAggregate{
				{ChannelID: channelIDs[0], Model: "text-1", Day: today, Total: 12, Succeeded: 10, LatestAt: now.Add(-time.Minute)},
				{ChannelID: channelIDs[0], Model: "img-1", Day: today, Total: 3, Succeeded: 3, LatestAt: now.Add(-time.Minute)},
			}, nil
		},
	})
	admin := testAdmin()
	ch, err := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name: "目录测试渠道", BaseURL: "https://catalog.example", APIKey: "sk-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	repo := channelsrepository.NewStore(db)
	// 图片用量计价模型（USD）：测试 ImagePricing 经过 2x 汇率 × 1.5x 分组倍率 = 3x 换算。
	if err := repo.SaveChannelModelWithPriceTiers(&channelsdto.ChannelModel{
		ChannelID: ch.ID, ModelKey: "img-1", ProviderModelKey: "img-1", DisplayName: "生图组",
		Capability: "image", Protocol: "openai-image", Enabled: true, PriceConfigured: true,
		PriceCurrency: "USD", BillingMode: "image_usage",
		CapabilityConfig: json.RawMessage(`{"version":1,"image":{"size":{"parameter":"size","values":["1024x1024"],"default":"1024x1024"},"references":{"maxImages":2}}}`),
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "tier-img", SelectorKey: "{}", BillingMode: "image_usage", Enabled: true, PriceConfigured: true,
			ImagePricing: &pricevalue.ImagePricing{
				InputPriceMicrocredits: 100_000,
				FreeInputImages:        1,
				OutputTiers:            []pricevalue.ImagePriceTier{{MaxPixels: 1024 * 1024, UnitPriceMicrocredits: 500_000}},
			},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	// 文本 Token 分时模型（USD）：测试 TokenPriceRules 启用过滤 + 3x 换算下发。
	if err := repo.SaveChannelModelWithPriceTiers(&channelsdto.ChannelModel{
		ChannelID: ch.ID, ModelKey: "text-1", ProviderModelKey: "text-1", DisplayName: "对话组",
		Capability: "text", Protocol: "openai-chat", Enabled: true, PriceConfigured: true,
		PriceCurrency: "USD", BillingMode: "token",
		CapabilityConfig: json.RawMessage(`{"version":1,"text":{"references":{"maxImages":4,"maxVideos":0}}}`),
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "tier-text", SelectorKey: "{}", BillingMode: "token", Enabled: true, PriceConfigured: true,
			InputTokenPriceMicrocredits:  1_000_000,
			OutputTokenPriceMicrocredits: 2_000_000,
			TokenPriceRulesEnabled:       true,
			TokenPriceRules: []pricevalue.TokenPriceRule{
				{Enabled: true, Weekdays: []int{1, 2, 3, 4, 5}, Start: "00:00", End: "08:00", InputTokenPriceMicrocredits: 500_000, OutputTokenPriceMicrocredits: 1_000_000},
				{Enabled: false, Weekdays: []int{6, 7}, Start: "00:00", End: "24:00", InputTokenPriceMicrocredits: 100_000, OutputTokenPriceMicrocredits: 200_000},
			},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	// 持久化后台分组序与前台 displayGroupOrder，验证互不覆盖且下发到目录。
	if _, err := svc.SaveAdminModelGroupOrder(admin, []string{"生图组", "对话组"}); err != nil {
		t.Fatal(err)
	}
	orderCfg, err := svc.SaveAdminDisplayGroupOrder(admin, []string{"对话组", "生图组"})
	if err != nil {
		t.Fatal(err)
	}
	if len(orderCfg.ModelGroupOrder) != 2 || orderCfg.ModelGroupOrder[0] != "生图组" || len(orderCfg.DisplayGroupOrder) != 2 || orderCfg.DisplayGroupOrder[0] != "对话组" {
		t.Fatalf("group order cfg = %#v", orderCfg)
	}

	catalog, err := svc.ModelCatalogForUser(Actor{ID: "user-1", Role: "user"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.DisplayGroupOrder) != 2 || catalog.DisplayGroupOrder[0] != "对话组" {
		t.Fatalf("displayGroupOrder = %#v", catalog.DisplayGroupOrder)
	}
	if len(catalog.Channels) != 1 || len(catalog.Channels[0].Models) != 2 {
		t.Fatalf("catalog channels = %#v", catalog.Channels)
	}

	byKey := map[string]channelssvc.PublicChannelModel{}
	for _, m := range catalog.Channels[0].Models {
		byKey[m.ModelKey] = m
	}

	// 验证 ImagePricing 3x 换算（100_000 -> 300_000, 500_000 -> 1_500_000）。
	imgModel := byKey["img-1"]
	if imgModel.PriceTiers[0].ImagePricing == nil ||
		imgModel.PriceTiers[0].ImagePricing.InputPriceMicrocredits != 300_000 ||
		imgModel.PriceTiers[0].ImagePricing.OutputTiers[0].UnitPriceMicrocredits != 1_500_000 {
		t.Fatalf("imagePricing not converted by group rate/multiplier: %#v", imgModel.PriceTiers[0].ImagePricing)
	}
	if imgModel.Availability == nil || imgModel.Availability.DataState != "insufficient" || imgModel.Availability.Rate24h != nil || len(imgModel.Availability.RecentResults) != 3 {
		t.Fatalf("img-1 availability = %#v", imgModel.Availability)
	}

	// 验证 TokenPriceRules 只下发启用规则且经 3x 换算（500_000 -> 1_500_000, 1_000_000 -> 3_000_000）。
	textModel := byKey["text-1"]
	rules := textModel.PriceTiers[0].TokenPriceRules
	if len(rules) != 1 || rules[0].InputTokenPriceMicrocredits != 1_500_000 || rules[0].OutputTokenPriceMicrocredits != 3_000_000 {
		t.Fatalf("tokenPriceRules not filtered/converted: %#v", rules)
	}
	if textModel.Availability == nil || textModel.Availability.DataState != "ready" || textModel.Availability.Rate24h == nil || len(textModel.Availability.RecentResults) != 10 {
		t.Fatalf("text-1 availability = %#v", textModel.Availability)
	}
	// 最近一次（最右侧）样本是 i=0（失败）。
	if textModel.Availability.RecentResults[9] != false {
		t.Fatalf("recentResults should be chronological with newest on right: %#v", textModel.Availability.RecentResults)
	}

	// 验证 30s TTL 缓存生效：第二次拉取目录不会重打 ModelHealthAggregates。
	if _, err := svc.ModelCatalogForUser(Actor{ID: "user-1", Role: "user"}, nil); err != nil {
		t.Fatal(err)
	}
	if healthCalls.Load() != 1 {
		t.Fatalf("expected 30s health cache hit, got %d calls", healthCalls.Load())
	}
}

func TestLogicalModelCapabilityScopeValidationRejectsOutOfRangeAndNarrowsThinking(t *testing.T) {
	db := testdb.OpenTestDB(t)
	svc := mustNewTestService(t, db, Deps{})
	admin := testAdmin()
	ch, err := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name: "逻辑路由渠道", BaseURL: "https://logic.example", APIKey: "sk-logic",
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := channelsrepository.NewStore(db)
	cm := &channelsdto.ChannelModel{
		ChannelID: ch.ID, ModelKey: "gpt-think", ProviderModelKey: "gpt-think", DisplayName: "思考模型",
		Capability: "text", Protocol: "openai-chat", Enabled: true, PriceConfigured: true,
		PriceCurrency: "credits", BillingMode: "token",
		CapabilityConfig: json.RawMessage(`{"version":1,"text":{"references":{"maxImages":4,"maxVideos":1},"thinking":{"mode":"levels","levels":["off","low","medium","high"],"default":"medium"}}}`),
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "tier-t1", SelectorKey: "{}", BillingMode: "token", Enabled: true, PriceConfigured: true,
			InputTokenPriceMicrocredits: 1000, OutputTokenPriceMicrocredits: 2000,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, InputTokenPriceMicrocredits: 500, OutputTokenPriceMicrocredits: 1000},
		}},
	}
	if err := repo.SaveChannelModelWithPriceTiers(cm); err != nil {
		t.Fatal(err)
	}

	// 1. 越界思考档位 "max"（即使保存停用草稿）必须返回 400 并指出越界项。
	_, err = svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code: "think-bad", Name: "越界测试", Capability: "text", Enabled: false, PricePolicy: "channel",
		CapabilitySpec: channelssvc.CapabilitySpec{
			Version: 1, Capability: "text",
			Inputs:  map[string]channelssvc.InputConstraint{"image": {Min: 0, Max: 4}},
			Options: map[string]channelssvc.OptionConstraint{"thinkingLevel": {Values: []any{"off", "max"}}},
		},
		Routes: []channelssvc.LogicalRouteRequest{{ChannelModelID: cm.ID, Enabled: true, Priority: 10, Weight: 10}},
	})
	if err == nil || !strings.Contains(err.Error(), "thinkingLevel") || !strings.Contains(err.Error(), "max") {
		t.Fatalf("expected 400 naming out-of-range thinkingLevel/max, got %v", err)
	}

	// 2. 合法收窄子集（image 0-2，thinkingLevel 收窄为 off/low）必须通过且收窄对外 ThinkingLevels。
	saved, err := svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code: "think-narrow", Name: "收窄思考", Capability: "text", Enabled: true, PricePolicy: "channel",
		CapabilitySpec: channelssvc.CapabilitySpec{
			Version: 1, Capability: "text",
			Inputs:  map[string]channelssvc.InputConstraint{"image": {Min: 0, Max: 2}},
			Options: map[string]channelssvc.OptionConstraint{"thinkingLevel": {Values: []any{"off", "low"}}},
		},
		Routes: []channelssvc.LogicalRouteRequest{{ChannelModelID: cm.ID, Enabled: true, Priority: 10, Weight: 10}},
	})
	if err != nil {
		t.Fatalf("narrowed logical model should succeed: %v", err)
	}
	if len(saved.ThinkingLevels) != 2 || saved.ThinkingLevels[0] != "off" || saved.ThinkingLevels[1] != "low" {
		t.Fatalf("narrowed ThinkingLevels = %#v", saved.ThinkingLevels)
	}
}
