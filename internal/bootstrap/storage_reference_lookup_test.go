package bootstrap

import (
	"context"
	"testing"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersmodel "mfncanvas/internal/modules/users/model"
	usersrepository "mfncanvas/internal/modules/users/repository"
	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	workflowsrepository "mfncanvas/internal/modules/workflows/repository"
)

func TestStorageReferenceLookupKeepsWorkflowAndImageHistoryResources(t *testing.T) {
	store := openTestStore(t)
	now := time.Now().UTC()
	for _, id := range []string{"res-wf-keep", "res-hist-keep", "res-free"} {
		if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
			ID: id, UserID: "u-ref", Kind: "image", Status: storagedto.ResourceStatusReady,
			Provider: "local", ObjectKey: "lookup/" + id + ".png", MimeType: "image/png", Size: 4,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := workflowsrepository.NewStore(store).SaveCreativeWorkflow(workflowsmodel.CreativeWorkflow{
		ID: "wf-keep", OwnerUserID: "u-ref", Name: "引用工作流", Catalog: workflowsmodel.WorkflowCatalogPersonal,
		Data: `{"image":"resource:res-wf-keep"}`, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := usersrepository.NewStore(store).SaveUserConfig(usersmodel.UserConfig{
		UserID: "u-ref", ImageHistory: `[{"storageKey":"resource:res-hist-keep"}]`,
		CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	lookup := storageReferenceLookup{store: store}
	wfRefs, err := lookup.ListReferences(store, "res-wf-keep")
	if err != nil {
		t.Fatal(err)
	}
	if len(wfRefs) == 0 {
		t.Fatal("workflow reference missing")
	}
	histRefs, err := lookup.ListReferences(store, "res-hist-keep")
	if err != nil {
		t.Fatal(err)
	}
	if len(histRefs) == 0 {
		t.Fatal("image history reference missing")
	}
	batchRefs, err := lookup.ListReferencesBatch(store, []string{"res-wf-keep", "res-hist-keep", "res-free"})
	if err != nil {
		t.Fatal(err)
	}
	if len(batchRefs["res-wf-keep"]) == 0 || len(batchRefs["res-hist-keep"]) == 0 || len(batchRefs["res-free"]) != 0 {
		t.Fatalf("unexpected batch refs: %+v", batchRefs)
	}

	svc := storagesvc.NewService(store, storagesvc.ServiceDeps{References: lookup})
	for _, id := range []string{"res-wf-keep", "res-hist-keep"} {
		outcome, relErr := svc.ReleaseUnreferencedResource(context.Background(), "u-ref", id)
		if relErr != nil || outcome != storagesvc.ResourceReleaseRetained {
			t.Fatalf("resource %s outcome=%s err=%v", id, outcome, relErr)
		}
		if _, getErr := storagerepository.NewStore(store).GetResource(id); getErr != nil {
			t.Fatalf("referenced resource %s deleted: %v", id, getErr)
		}
	}
}

func TestStorageReferenceLookupQueryFailureBlocksDelete(t *testing.T) {
	store := openTestStore(t)
	now := time.Now().UTC()
	if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
		ID: "res-fail", UserID: "u-ref", Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "lookup/res-fail.png", MimeType: "image/png", Size: 4,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	svc := storagesvc.NewService(store, storagesvc.ServiceDeps{References: storageReferenceLookup{store: store}})

	if err := store.Migrator().DropTable(&storagemodel.ResourceReference{}); err != nil {
		t.Fatal(err)
	}
	if _, err := (storageReferenceLookup{store: store}).ListReferences(store, "res-fail"); err == nil {
		t.Fatal("resource_references query failure must propagate")
	}
	if _, err := (storageReferenceLookup{store: store}).ListReferencesBatch(store, []string{"res-fail"}); err == nil {
		t.Fatal("resource_references batch query failure must propagate")
	}
	if _, err := svc.ReleaseUnreferencedResource(context.Background(), "u-ref", "res-fail"); err == nil {
		t.Fatal("reference lookup failure must not delete resource")
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-fail"); err != nil {
		t.Fatalf("resource deleted after reference lookup failure: %v", err)
	}
}
