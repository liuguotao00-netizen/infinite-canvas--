package service

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"

	channelsmodel "mfncanvas/internal/modules/channels/model"
)

func TestPluginCatalogModelTypePicksFirstGenerationCapability(t *testing.T) {
	if got := PluginCatalogModelType([]string{"chat", "IMAGE", "video"}); got != "image" {
		t.Fatalf("model type = %q", got)
	}
	if got := PluginCatalogModelType([]string{"embedding"}); got != "" {
		t.Fatalf("unknown capability should be empty, got %q", got)
	}
}

func TestLoadChannelModelForGenerationPrefersIDThenChannelKey(t *testing.T) {
	store := testdb.OpenTestDB(t)
	row := channelsmodel.ChannelModel{
		ID: "cm-lookup", ChannelID: "ch-lookup", ModelKey: "m-lookup", ProviderModelKey: "m-lookup",
		DisplayName: "查找模型", Capability: "text", Enabled: true, PriceCurrency: "credits", BillingMode: "fixed_request",
	}
	if err := store.Create(&row).Error; err != nil {
		t.Fatal(err)
	}

	byID, found, err := LoadChannelModelForGeneration(store, row.ID, "other", "other")
	if err != nil || !found || byID.ID != row.ID {
		t.Fatalf("id lookup found=%v id=%s err=%v", found, byID.ID, err)
	}
	byKey, found, err := LoadChannelModelForGeneration(store, "", row.ChannelID, row.ModelKey)
	if err != nil || !found || byKey.ID != row.ID {
		t.Fatalf("channel+model lookup found=%v id=%s err=%v", found, byKey.ID, err)
	}
	missing, found, err := LoadChannelModelForGeneration(store, "missing", "", "")
	if err != nil || found || missing.ID != "" {
		t.Fatalf("missing lookup found=%v id=%s err=%v", found, missing.ID, err)
	}
}

func TestLoadChannelModelPricingSnapshotProjectsSharedTiers(t *testing.T) {
	store := testdb.OpenTestDB(t)
	row := channelsmodel.ChannelModel{
		ID: "cm-price", ChannelID: "ch-price", ModelKey: "m-price", ProviderModelKey: "m-price",
		DisplayName: "报价模型", Capability: "text", Enabled: true, PriceCurrency: "credits",
		BillingMode: "fixed_request", PriceVersion: 3, ReferenceVideoBilling: true,
	}
	if err := store.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	tier := channelsmodel.ChannelModelPriceTier{
		ID: "tier-price", ChannelModelID: row.ID, Name: "默认档", SelectorKey: "{}", SelectorJSON: "{}",
		BillingMode: "fixed_request", UnitPriceMicrocredits: 1200, PriceConfigured: true, Enabled: true, SortOrder: 1,
		Resolution: "*",
	}
	if err := store.Create(&tier).Error; err != nil {
		t.Fatal(err)
	}

	snapshot, err := LoadChannelModelPricingSnapshot(store, row.ChannelID, row.ModelKey)
	if err != nil || snapshot == nil {
		t.Fatalf("snapshot=%v err=%v", snapshot, err)
	}
	if snapshot.ChannelID != row.ChannelID || snapshot.ModelKey != row.ModelKey || snapshot.PriceVersion != 3 || !snapshot.ReferenceVideoBilling {
		t.Fatalf("snapshot header = %#v", snapshot)
	}
	if len(snapshot.Tiers) != 1 || snapshot.Tiers[0].ID != "tier-price" || snapshot.Tiers[0].UnitPriceMicrocredits != 1200 {
		t.Fatalf("snapshot tiers = %#v", snapshot.Tiers)
	}
}
