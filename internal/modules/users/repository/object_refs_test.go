package repository

import (
	"testing"

	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/database"
)

func TestListStorageObjectReferencesPropagatesQueryErrors(t *testing.T) {
	store := database.OpenTestDB(t)
	repo := NewStore(store)
	if err := store.Create(&usersdto.Asset{
		ID: "a1", UserID: "u1", Title: "封面", Payload: `{"id":"resource:res-9"}`, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}).Error; err != nil {
		t.Fatal(err)
	}
	refs, err := repo.ListStorageObjectReferences("res-9")
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].ID != "a1" {
		t.Fatalf("refs=%+v", refs)
	}
	if err := store.Migrator().DropTable(&usersdto.Asset{}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ListStorageObjectReferences("res-9"); err == nil {
		t.Fatal("asset reference query failure must propagate")
	}
}

func TestListStorageObjectReferencesFindsImageHistoryAndQueryErrors(t *testing.T) {
	store := database.OpenTestDB(t)
	repo := NewStore(store)
	if err := store.Create(&usersdto.UserConfig{
		UserID: "u-hist", ImageHistory: `[{"storageKey":"resource:res-hist"}]`,
		CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}).Error; err != nil {
		t.Fatal(err)
	}
	refs, err := repo.ListStorageObjectReferences("res-hist")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range refs {
		if item.Kind == "生图历史" && item.ID == "u-hist" {
			found = true
		}
	}
	if !found {
		t.Fatalf("image history refs=%+v", refs)
	}
	if err := store.Migrator().DropTable(&usersdto.UserConfig{}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ListStorageObjectReferences("res-hist"); err == nil {
		t.Fatal("image history reference query failure must propagate")
	}
}
