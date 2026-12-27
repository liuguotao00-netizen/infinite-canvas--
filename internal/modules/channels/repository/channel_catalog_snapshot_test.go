package repository

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"
)

func TestCreateMissingChannelModelsBatchSkipsActiveAndReimportsSoftDeleted(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC()

	// 预置一条活跃行和一条软删除行：活跃行不得被覆盖或重复插入；软删除行应允许重新导入为新活跃行。
	active := channelsmodel.ChannelModel{
		ID: "cm-active", ChannelID: "ch-1", ModelKey: "model-existing",
		DisplayName: "Existing Custom Name", Protocol: "openai-chat", Enabled: true,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&active).Error; err != nil {
		t.Fatalf("seed active model failed: %v", err)
	}
	softDeleted := channelsmodel.ChannelModel{
		ID: "cm-deleted", ChannelID: "ch-1", ModelKey: "model-deleted",
		DisplayName: "Deleted Model", Protocol: "openai-chat", Enabled: false,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&softDeleted).Error; err != nil {
		t.Fatalf("seed soft-deleted model failed: %v", err)
	}
	if err := db.Delete(&softDeleted).Error; err != nil {
		t.Fatalf("soft delete model failed: %v", err)
	}

	items := []channelsdto.ChannelModel{
		{ChannelID: "ch-1", ModelKey: "model-existing", DisplayName: "Overwrite Attempt"},
		{ChannelID: "ch-1", ModelKey: "model-deleted", DisplayName: "Reimported Model"},
		{ChannelID: "ch-1", ModelKey: "model-new-1", DisplayName: "New 1"},
		{ChannelID: "ch-1", ModelKey: "model-new-1", DisplayName: "Dup In Batch"},
		{ChannelID: "ch-1", ModelKey: "model-new-2", DisplayName: "New 2"},
		{ChannelID: "  ", ModelKey: "model-invalid"},
	}

	added, err := store.CreateMissingChannelModels(items)
	if err != nil {
		t.Fatalf("CreateMissingChannelModels failed: %v", err)
	}
	if added != 3 {
		t.Fatalf("expected added=3 (model-deleted reimported + model-new-1 + model-new-2), got %d", added)
	}

	// 验证已有活跃行未被覆盖。
	var reloaded channelsmodel.ChannelModel
	if err := db.Where("id = ?", "cm-active").First(&reloaded).Error; err != nil {
		t.Fatalf("reload active model failed: %v", err)
	}
	if reloaded.DisplayName != "Existing Custom Name" {
		t.Fatalf("existing model must not be overwritten, got %q", reloaded.DisplayName)
	}

	// 验证原软删模型已作为新活跃行成功重新导入，且保留历史软删记录。
	var reimported channelsmodel.ChannelModel
	if err := db.Where("channel_id = ? AND model_key = ?", "ch-1", "model-deleted").First(&reimported).Error; err != nil {
		t.Fatalf("reload reimported model failed: %v", err)
	}
	if reimported.ID == "cm-deleted" || reimported.DisplayName != "Reimported Model" {
		t.Fatalf("unexpected reimported model: id=%q displayName=%q", reimported.ID, reimported.DisplayName)
	}
	var totalDeletedKeyRows int64
	if err := db.Unscoped().Model(&channelsmodel.ChannelModel{}).Where("channel_id = ? AND model_key = ?", "ch-1", "model-deleted").Count(&totalDeletedKeyRows).Error; err != nil {
		t.Fatalf("count unscoped rows failed: %v", err)
	}
	if totalDeletedKeyRows != 2 {
		t.Fatalf("expected 2 total rows (1 soft-deleted + 1 reimported active), got %d", totalDeletedKeyRows)
	}

	// 验证再次幂等调用 added=0（不撞 PG 42P10，也不重复插入活跃行）。
	addedAgain, err := store.CreateMissingChannelModels(items)
	if err != nil {
		t.Fatalf("second CreateMissingChannelModels failed: %v", err)
	}
	if addedAgain != 0 {
		t.Fatalf("expected addedAgain=0, got %d", addedAgain)
	}

	// 验证 Store.WithContext 正确传播已取消上下文。
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ctxErr := store.WithContext(cancelledCtx).GetChannelCatalogSnapshot("ch-1"); !errors.Is(ctxErr, context.Canceled) {
		t.Fatalf("expected context.Canceled from WithContext(cancelledCtx), got %v", ctxErr)
	}
}
