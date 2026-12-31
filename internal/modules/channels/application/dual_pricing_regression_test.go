package application

import (
	"encoding/json"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/shared/protocol"
)

func dualPricingService(t *testing.T, db *gorm.DB) (Service, *protocol.Registry, Actor) {
	t.Helper()
	registry := testRegistry(t)
	svc := mustNewTestService(t, db, Deps{
		ProtocolRegistry: func() (*protocol.Registry, error) { return registry, nil },
		AppendAudit: func(*gorm.DB, string, string, string, string, string, map[string]any) error {
			return nil
		},
	})
	return svc, registry, testAdmin()
}

func TestCostOnlyChannelModelCanEnableAndBackUnifiedLogicalModel(t *testing.T) {
	db := testdb.OpenTestDB(t)
	if err := channelsrepository.NewStore(db).UpsertModelChannel(channelsdto.ModelChannel{
		ID: "c1", Name: "渠道一", APIFormat: channelssvc.ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	svc, registry, admin := dualPricingService(t, db)
	protoID := audioProtocolID(t, registry)
	input := channelssvc.AdminChannelModelSaveInput{
		ModelKey: "tts-cost-only", ProviderModelKey: "tts-cost-only", DisplayName: "仅成本线路",
		Capability: "audio", Protocol: protoID, Enabled: true,
		BillingMode: "fixed_request", PriceCurrency: "credits",
		PriceTiers: []channelssvc.AdminChannelModelPriceTierInput{{
			ID: "tier-cost", Name: "成本档", BillingMode: "fixed_request", Enabled: true, PriceConfigured: false,
			CostPricing: &pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 400},
		}},
	}
	detail, err := svc.AdminCreateChannelModel(admin, "c1", input)
	if err != nil {
		t.Fatalf("cost-only enabled channel model must be accepted: %v", err)
	}
	if !detail.Enabled || len(detail.PriceTiers) != 1 || !detail.PriceTiers[0].Enabled || detail.PriceTiers[0].PriceConfigured {
		t.Fatalf("cost-only detail = %#v", detail)
	}
	if !detail.PriceTiers[0].CostPricing.Configured || detail.PriceTiers[0].CostPricing.UnitPriceMicrocredits != 400 {
		t.Fatalf("cost snapshot readback = %#v", detail.PriceTiers[0].CostPricing)
	}
	if _, err := svc.AdminSetChannelModelEnabled(admin, detail.ID, false); err != nil {
		t.Fatalf("disable cost-only model: %v", err)
	}
	enabled, err := svc.AdminSetChannelModelEnabled(admin, detail.ID, true)
	if err != nil || !enabled.Enabled {
		t.Fatalf("re-enable cost-only model = %#v err=%v", enabled, err)
	}
	created, err := svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code: "tts-cost-only", Name: "仅成本统一价", Capability: "audio", Enabled: true,
		PricePolicy: "unified", BillingMode: "fixed_request", UnitPriceMicrocredits: 800,
		CapabilitySpec: channelssvc.CapabilitySpec{Version: 1, Capability: "audio"},
		DefaultOptions: map[string]any{},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: detail.ID, Enabled: true, Priority: 100, Weight: 100}},
	})
	if err != nil {
		t.Fatalf("unified logical model must accept cost-only route: %v", err)
	}
	if !created.Available || created.PricePolicy != "unified" {
		t.Fatalf("unified admin readback = %#v", created)
	}
	publicModels, err := svc.PublicLogicalModelsForUser(Actor{ID: "u1", Role: "user"}, nil)
	if err != nil || len(publicModels) != 1 || !publicModels[0].Available {
		t.Fatalf("public logical models = %#v err=%v", publicModels, err)
	}
}

func TestChannelPolicyLogicalModelRejectsRouteWithoutRequiredCost(t *testing.T) {
	db := testdb.OpenTestDB(t)
	if err := channelsrepository.NewStore(db).UpsertModelChannel(channelsdto.ModelChannel{
		ID: "c1", Name: "渠道一", APIFormat: channelssvc.ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	svc, registry, admin := dualPricingService(t, db)
	protoID := audioProtocolID(t, registry)
	_, err := svc.AdminCreateChannelModel(admin, "c1", channelssvc.AdminChannelModelSaveInput{
		ModelKey: "tts-sale-only", ProviderModelKey: "tts-sale-only", DisplayName: "仅售价线路",
		Capability: "audio", Protocol: protoID, Enabled: true,
		BillingMode: "fixed_request", PriceCurrency: "credits",
		PriceTiers: []channelssvc.AdminChannelModelPriceTierInput{{
			ID: "tier-sale", Name: "售价档", BillingMode: "fixed_request", UnitPriceMicrocredits: 1000,
			Enabled: true, PriceConfigured: true,
		}},
	})
	if err != nil {
		t.Fatalf("sale-only model creation: %v", err)
	}
	row, found, err := channelsrepository.NewStore(db).GetChannelModel("c1", "tts-sale-only")
	if err != nil || !found {
		t.Fatalf("load model found=%v err=%v", found, err)
	}
	if _, err := svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code: "tts-channel-no-cost", Name: "缺成本渠道价", Capability: "audio", Enabled: true,
		PricePolicy:    "channel",
		CapabilitySpec: channelssvc.CapabilitySpec{Version: 1, Capability: "audio"},
		DefaultOptions: map[string]any{},
		Routes:         []channelssvc.LogicalRouteRequest{{ChannelModelID: row.ID, Enabled: true, Priority: 100, Weight: 100}},
	}); err == nil {
		t.Fatal("channel logical model with route missing required cost must be rejected")
	}
}

func TestSourceChannelModelSyncPreservesUnifiedPolicyAndPriceFields(t *testing.T) {
	db := testdb.OpenTestDB(t)
	if err := channelsrepository.NewStore(db).UpsertModelChannel(channelsdto.ModelChannel{
		ID: "c1", Name: "渠道一", APIFormat: channelssvc.ChannelAPIFormatOpenAI, BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	svc, _, admin := dualPricingService(t, db)
	profile, err := json.Marshal(channelssvc.DefaultModelCapabilityConfigForProtocol("chat-completion", "text", "gpt-5"))
	if err != nil {
		t.Fatal(err)
	}
	source, err := svc.AdminCreateChannelModel(admin, "c1", channelssvc.AdminChannelModelSaveInput{
		ModelKey: "gpt-sync", ProviderModelKey: "gpt-sync", DisplayName: "同步源", Capability: "text",
		Protocol: "chat-completion", Enabled: true, BillingMode: "fixed_request", PriceCurrency: "credits",
		CapabilityConfig: profile,
		PriceTiers: []channelssvc.AdminChannelModelPriceTierInput{{
			ID: "tier-sync", Name: "默认", BillingMode: "fixed_request", UnitPriceMicrocredits: 800_000,
			Enabled: true, PriceConfigured: true,
			CostPricing: &pricevalue.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 500_000},
		}},
	})
	if err != nil {
		t.Fatalf("create source channel model: %v", err)
	}
	if _, err := svc.SaveAdminLogicalModel(admin, "", channelssvc.LogicalModelRequest{
		Code: "sync-unified", Name: "同步统一价", Capability: "text", Enabled: true,
		PricePolicy: "unified", BillingMode: "fixed_request", UnitPriceMicrocredits: 1_000_000,
		SourceChannelModelID: source.ID,
		CapabilitySpec:       channelssvc.CapabilitySpec{Version: 1, Capability: "text"},
		DefaultOptions:       map[string]any{},
	}); err != nil {
		t.Fatalf("sync unified logical model: %v", err)
	}
	saved, err := channelsrepository.NewStore(db).ListLogicalModels(true)
	if err != nil || len(saved) != 1 {
		t.Fatalf("saved logical models = %#v err=%v", saved, err)
	}
	item := saved[0]
	if item.PricePolicy != "unified" || item.UnitPriceMicrocredits != 1_000_000 || item.BillingMode != "fixed_request" {
		t.Fatalf("source sync overwrote unified pricing: %#v", item)
	}
	if item.SourceChannelModelID != source.ID {
		t.Fatalf("source channel model id = %q, want %q", item.SourceChannelModelID, source.ID)
	}
	readback, err := svc.AdminLogicalModels(admin)
	if err != nil || len(readback) != 1 || readback[0].PricePolicy != "unified" || readback[0].UnitPriceMicrocredits != 1_000_000 {
		t.Fatalf("admin readback = %#v err=%v", readback, err)
	}
}
