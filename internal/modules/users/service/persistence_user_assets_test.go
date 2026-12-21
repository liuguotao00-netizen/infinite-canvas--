package service

import (
	database "mfncanvas/internal/platform/database"

	usersdto "mfncanvas/internal/modules/users/dto"

	usersrepository "mfncanvas/internal/modules/users/repository"
	"testing"
	"time"
)

// 素材表归属列仍是 user_id，只有画布四表迁移为 owner_key；计数查询必须与表结构一致，否则配额会被绕过。
func TestCountAssetsUsesUserIDColumn(t *testing.T) {
	store := database.OpenTestDB(t)

	now := time.Now().UTC().Format(time.RFC3339)
	if err := usersrepository.NewStore(store).SaveAssetRow(&usersdto.Asset{ID: "asset-count-1", UserID: "asset-owner-a", Title: "a1", Status: usersdto.AssetStatusConfirmed, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := usersrepository.NewStore(store).SaveAssetRow(&usersdto.Asset{ID: "asset-count-2", UserID: "asset-owner-a", Title: "a2", Status: usersdto.AssetStatusConfirmed, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := usersrepository.NewStore(store).SaveAssetRow(&usersdto.Asset{ID: "asset-count-3", UserID: "asset-owner-b", Title: "b1", Status: usersdto.AssetStatusConfirmed, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	count, err := usersrepository.NewStore(store).CountAssets("asset-owner-a")
	if err != nil {
		t.Fatalf("CountAssets failed: %v", err)
	}
	if count != 2 {
		t.Fatalf("CountAssets(asset-owner-a)=%d want 2", count)
	}
	other, err := usersrepository.NewStore(store).CountAssets("asset-owner-c")
	if err != nil || other != 0 {
		t.Fatalf("CountAssets(asset-owner-c)=%d err=%v want 0", other, err)
	}
}
