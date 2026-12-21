package repository

import (
	"testing"

	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	"mfncanvas/internal/platform/database"
)

func TestListStorageObjectReferencesFindsWorkflowDataAndQueryErrors(t *testing.T) {
	store := database.OpenTestDB(t)
	repo := NewStore(store)
	if err := store.Create(&workflowsmodel.CreativeWorkflow{
		ID: "wf-1", OwnerUserID: "u1", Name: "海报", Catalog: workflowsmodel.WorkflowCatalogPersonal,
		Data: `{"cover":"resource:res-wf"}`, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}).Error; err != nil {
		t.Fatal(err)
	}
	refs, err := repo.ListStorageObjectReferences("res-wf")
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].ID != "wf-1" {
		t.Fatalf("refs=%+v", refs)
	}
	if err := store.Migrator().DropTable(&workflowsmodel.CreativeWorkflow{}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ListStorageObjectReferences("res-wf"); err == nil {
		t.Fatal("workflow reference query failure must propagate")
	}
}
