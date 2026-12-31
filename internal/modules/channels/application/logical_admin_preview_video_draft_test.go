package application

import (
	"encoding/json"
	"slices"
	"testing"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/testutil/testdb"
)

// TestPreviewLogicalModelCapabilityProjectsVideoDraft 验证能力预览响应投影 videoDraft：
// 1) 多条支持样片线路按优先级与成片分辨率交集聚合 videoDraft；
// 2) 当价档仅配置 720p 不包含 480p 预览档时，受价档裁剪后的预览不虚假暴露 videoDraft；
// 3) 非视频能力模型不投影 videoDraft。
func TestPreviewLogicalModelCapabilityProjectsVideoDraft(t *testing.T) {
	db := testdb.OpenTestDB(t)
	svc := mustNewTestService(t, db, Deps{})
	admin := testAdmin()

	ch, err := svc.AdminCreateChannel(admin, channelssvc.AdminChannelCreateInput{
		Name: "样片预览渠道", BaseURL: "https://draft-preview.example", APIKey: "sk-draft",
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	repo := channelsrepository.NewStore(db)

	capWithDraftA := json.RawMessage(`{
		"version": 1,
		"video": {
			"operations": ["text_to_video"],
			"ratios": ["16:9"],
			"resolutions": ["480p", "720p", "1080p", "4k"],
			"duration": {"selection": "enum", "values": [5], "default": 5},
			"draft": {"resolution": "480p", "finalResolutions": ["720p", "1080p", "4k"], "referenceOnly": true}
		}
	}`)
	capWithDraftB := json.RawMessage(`{
		"version": 1,
		"video": {
			"operations": ["text_to_video"],
			"ratios": ["16:9"],
			"resolutions": ["480p", "720p", "1080p"],
			"duration": {"selection": "enum", "values": [5], "default": 5},
			"draft": {"resolution": "480p", "finalResolutions": ["720p", "1080p"], "referenceOnly": false}
		}
	}`)

	wildcardTier := func(id string) []channelsdto.ChannelModelPriceTier {
		return []channelsdto.ChannelModelPriceTier{{
			ID: id, SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "per_second",
			UnitPriceMicrocredits: 1000, Enabled: true, PriceConfigured: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500},
		}}
	}

	cmA := channelsdto.ChannelModel{
		ChannelID: ch.ID, ModelKey: "seedance-a", ProviderModelKey: "seedance-a", DisplayName: "样片线A",
		Capability: "video", Protocol: "volcengine-ark-seedance-25", Enabled: true, PriceConfigured: true,
		PriceCurrency: "credits", BillingMode: "per_second", PriceVersion: 1,
		CapabilityConfig: capWithDraftA, PriceTiers: wildcardTier("tier-draft-a"),
	}
	cmB := channelsdto.ChannelModel{
		ChannelID: ch.ID, ModelKey: "seedance-b", ProviderModelKey: "seedance-b", DisplayName: "样片线B",
		Capability: "video", Protocol: "volcengine-ark-seedance-25", Enabled: true, PriceConfigured: true,
		PriceCurrency: "credits", BillingMode: "per_second", PriceVersion: 1,
		CapabilityConfig: capWithDraftB, PriceTiers: wildcardTier("tier-draft-b"),
	}
	// 仅配置 720p 价档（无 480p 预览档价档）：价档收紧后不允许 480p，不得虚假暴露 videoDraft。
	cm720Only := channelsdto.ChannelModel{
		ChannelID: ch.ID, ModelKey: "seedance-720-only", ProviderModelKey: "seedance-720-only", DisplayName: "缺480p价档",
		Capability: "video", Protocol: "volcengine-ark-seedance-25", Enabled: true, PriceConfigured: true,
		PriceCurrency: "credits", BillingMode: "per_second", PriceVersion: 1,
		CapabilityConfig: capWithDraftA,
		PriceTiers: []channelsdto.ChannelModelPriceTier{{
			ID: "tier-draft-720-only", SelectorKey: `{"vquality":"720p"}`, SelectorJSON: `{"vquality":"720p"}`,
			Selector: map[string]string{"vquality": "720p"}, BillingMode: "per_second",
			UnitPriceMicrocredits: 1000, Enabled: true, PriceConfigured: true,
			CostPricing: pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500},
		}},
	}
	for _, cm := range []*channelsdto.ChannelModel{&cmA, &cmB, &cm720Only} {
		if err := repo.SaveChannelModelWithPriceTiers(cm); err != nil {
			t.Fatalf("save %s: %v", cm.ModelKey, err)
		}
	}

	// 1. 单条完整样片线路：投影 480p + [720p, 1080p, 4k] + referenceOnly=true。
	singlePreview, err := svc.PreviewLogicalModelCapability(admin, channelssvc.LogicalCapabilityPreviewRequest{
		Capability:  "video",
		PricePolicy: "channel",
		Routes:      []channelssvc.LogicalRouteRequest{{ChannelModelID: cmA.ID, Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatalf("single preview: %v", err)
	}
	if singlePreview.VideoDraft == nil || singlePreview.VideoDraft.Resolution != "480p" ||
		!slices.Equal(singlePreview.VideoDraft.FinalResolutions, []string{"720p", "1080p", "4k"}) ||
		!singlePreview.VideoDraft.ReferenceOnly {
		t.Fatalf("unexpected single preview videoDraft: %#v", singlePreview.VideoDraft)
	}

	// 2. 双线路聚合：成片分辨率交集 [720p, 1080p]，referenceOnly 交集 false。
	dualPreview, err := svc.PreviewLogicalModelCapability(admin, channelssvc.LogicalCapabilityPreviewRequest{
		Capability:  "video",
		PricePolicy: "channel",
		Routes: []channelssvc.LogicalRouteRequest{
			{ChannelModelID: cmA.ID, Enabled: true, Priority: 100, Weight: 100},
			{ChannelModelID: cmB.ID, Enabled: true, Priority: 80, Weight: 100},
		},
	})
	if err != nil {
		t.Fatalf("dual preview: %v", err)
	}
	if dualPreview.VideoDraft == nil || dualPreview.VideoDraft.Resolution != "480p" ||
		!slices.Equal(dualPreview.VideoDraft.FinalResolutions, []string{"720p", "1080p"}) ||
		dualPreview.VideoDraft.ReferenceOnly {
		t.Fatalf("unexpected dual preview videoDraft: %#v", dualPreview.VideoDraft)
	}

	// 3. 缺少 480p 价档导致 bounds.Union.Options["vquality"] 不含 480p：不得暴露 videoDraft。
	tightPreview, err := svc.PreviewLogicalModelCapability(admin, channelssvc.LogicalCapabilityPreviewRequest{
		Capability:  "video",
		PricePolicy: "channel",
		Routes:      []channelssvc.LogicalRouteRequest{{ChannelModelID: cm720Only.ID, Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatalf("tight preview: %v", err)
	}
	if tightPreview.VideoDraft != nil {
		t.Fatalf("preview without 480p tier must not expose videoDraft, got %#v", tightPreview.VideoDraft)
	}
}
