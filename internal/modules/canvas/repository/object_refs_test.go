package repository

import (
	"testing"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	"mfncanvas/internal/platform/database"
)

func TestListStorageObjectReferencesReturnsQueryHitsAndErrors(t *testing.T) {
	store := database.OpenTestDB(t)
	repo := NewStore(store)
	if err := store.Create(&canvasmodel.CanvasProject{
		OwnerKey: "u1", ID: "p1", ProjectData: `{"src":"resource:res-1"}`, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}).Error; err != nil {
		t.Fatal(err)
	}
	refs, err := repo.ListStorageObjectReferences("res-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].ID != "p1" {
		t.Fatalf("refs=%+v", refs)
	}
	if err := store.Migrator().DropTable(&canvasmodel.CanvasProject{}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ListStorageObjectReferences("res-1"); err == nil {
		t.Fatal("reference query failure must propagate")
	}
}
