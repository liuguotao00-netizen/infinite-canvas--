package repository

import (
	"context"
	"testing"
	"time"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	"mfncanvas/internal/testutil/testdb"
)

func TestP3_BB3_SoftDeleteChannelModelNeverRevivesOrHits23505(t *testing.T) {
	db := testdb.OpenTestDB(t)
	repo := NewStore(db)
	if err := repo.UpsertModelChannel(channelsdto.ModelChannel{
		ID: "ch-bb3", Name: "BB3", APIFormat: "openai", BaseURL: "https://api.example", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. 创建初始模型并软删除。
	first := channelsdto.ChannelModel{
		ChannelID: "ch-bb3", ModelKey: "gpt-4o", ProviderModelKey: "gpt-4o", DisplayName: "First",
		Capability: "text", Protocol: "openai-chat", Enabled: true, PriceCurrency: "credits", BillingMode: "fixed_request",
		PriceTiers: []channelsdto.ChannelModelPriceTier{
			{SelectorKey: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 1000, Enabled: true, PriceConfigured: true},
		},
	}
	if err := repo.SaveChannelModelWithPriceTiers(&first); err != nil {
		t.Fatalf("create first model: %v", err)
	}
	firstID := first.ID
	if _, err := repo.DeleteChannelModels(nil, "ch-bb3", []string{firstID}, time.Now()); err != nil {
		t.Fatalf("soft delete first model: %v", err)
	}

	// 2. 重建同名模型必须获得全新 ID，历史软删行保持软删且主键不可变。
	second := channelsdto.ChannelModel{
		ChannelID: "ch-bb3", ModelKey: "gpt-4o", ProviderModelKey: "gpt-4o", DisplayName: "Second",
		Capability: "text", Protocol: "openai-chat", Enabled: true, PriceCurrency: "credits", BillingMode: "fixed_request",
		PriceTiers: []channelsdto.ChannelModelPriceTier{
			{SelectorKey: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 2000, Enabled: true, PriceConfigured: true},
		},
	}
	if err := repo.SaveChannelModelWithPriceTiers(&second); err != nil {
		t.Fatalf("recreate same model_key after soft delete: %v", err)
	}
	if second.ID == firstID {
		t.Fatalf("recreated model reused soft-deleted ID %q", firstID)
	}

	// 3. 当软删行与活跃行同时存在时，编辑活跃行（无论通过 SaveChannelModelWithPriceTiers 还是 UpsertChannelModel）
	// 均绝不能复活软删行或撞 idx_channel_model_key_active 23505。
	second.DisplayName = "Second Edited"
	if err := repo.SaveChannelModelWithPriceTiers(&second); err != nil {
		t.Fatalf("edit active model while soft-deleted sibling exists: %v", err)
	}
	if second.ID == firstID {
		t.Fatalf("edited active model switched to soft-deleted ID %q", firstID)
	}
	second.DisplayName = "Second Upserted"
	if err := repo.UpsertChannelModel(second); err != nil {
		t.Fatalf("UpsertChannelModel while soft-deleted sibling exists: %v", err)
	}

	var firstRow channelsmodel.ChannelModel
	if err := db.Unscoped().Where("id = ?", firstID).First(&firstRow).Error; err != nil {
		t.Fatalf("query soft-deleted row: %v", err)
	}
	if !firstRow.DeletedAt.Valid {
		t.Fatalf("historical soft-deleted row %q was revived!", firstID)
	}
	got, found, err := repo.GetChannelModelByID(second.ID)
	if err != nil || !found || got.DisplayName != "Second Upserted" {
		t.Fatalf("active row mismatch: got=%#v found=%v err=%v", got, found, err)
	}
}

func TestP3_HE1_RepositoryReadErrorsNotSwallowed(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	repo := NewStore(db).WithContext(ctx)

	if _, err := repo.ChannelPriceConfigured("ch-1", "m-1"); err == nil {
		t.Fatal("ChannelPriceConfigured must propagate DB/context error instead of returning (false, nil)")
	}
	if _, _, err := repo.GetChannelModelByID("cm-1"); err == nil {
		t.Fatal("GetChannelModelByID must propagate DB/context error instead of returning (zero, false, nil)")
	}
}
