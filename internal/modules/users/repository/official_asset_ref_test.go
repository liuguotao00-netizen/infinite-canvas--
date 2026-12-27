package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"

	storagedto "mfncanvas/internal/modules/storage/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
)

func TestSaveAndDeleteOfficialAssetSyncsResourceReferences(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := NewStore(store)

	saved, err := repo.SaveAsset(usersdto.OfficialAsset{
		ID:       "off-1",
		Title:    "官方模板",
		CoverURL: "resource:res-off-cover",
		URL:      "/api/resources/res-off-main/file",
	})
	if err != nil {
		t.Fatalf("SaveAsset: %v", err)
	}
	if saved.ID != "off-1" {
		t.Fatalf("saved.ID = %q", saved.ID)
	}

	var count int64
	if err := store.Table("resource_references").
		Where("owner_type = ? AND owner_id = ? AND resource_id IN ?",
			storagedto.ResourceReferenceOwnerOfficialAsset, "off-1", []string{"res-off-cover", "res-off-main"}).
		Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("expected 2 official_asset resource_references, count=%d err=%v", count, err)
	}

	if err := repo.DeleteAsset("off-1"); err != nil {
		t.Fatalf("DeleteAsset: %v", err)
	}
	if err := store.Table("resource_references").
		Where("owner_type = ? AND owner_id = ?", storagedto.ResourceReferenceOwnerOfficialAsset, "off-1").
		Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("expected 0 official_asset resource_references after delete, count=%d err=%v", count, err)
	}
}
