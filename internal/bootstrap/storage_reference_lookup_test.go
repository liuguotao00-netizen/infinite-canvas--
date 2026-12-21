package bootstrap

import (
	"context"
	"testing"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	workflowsmodel "mfncanvas/internal/modules/workflows/model"
)

func TestStorageReferenceLookupKeepsWorkflowAndImageHistoryResources(t *testing.T) {
	store := openTestStore(t)
	now := time.Now().UTC()
	for _, id := range []string{"res-wf-keep", "res-hist-keep"} {
		if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
			ID: id, UserID: "u-ref", Kind: "image", Status: storagedto.ResourceStatusReady,
			Provider: "local", ObjectKey: "lookup/" + id + ".png", MimeType: "image/png", Size: 4,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Create(&workflowsmodel.CreativeWorkflow{
		ID: "wf-keep", OwnerUserID: "u-ref", Name: "引用工作流", Catalog: workflowsmodel.WorkflowCatalogPersonal,
		Data: `{"image":"resource:res-wf-keep"}`, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&usersdto.UserConfig{
		UserID: "u-ref", ImageHistory: `[{"storageKey":"resource:res-hist-keep"}]`,
		CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}).Error; err != nil {
		t.Fatal(err)
	}

	lookup := storageReferenceLookup{store: store}
	wfRefs, err := lookup.ListReferences("res-wf-keep")
	if err != nil {
		t.Fatal(err)
	}
	if len(wfRefs) == 0 {
		t.Fatal("workflow reference missing")
	}
	histRefs, err := lookup.ListReferences("res-hist-keep")
	if err != nil {
		t.Fatal(err)
	}
	if len(histRefs) == 0 {
		t.Fatal("image history reference missing")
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

	if err := store.Migrator().DropTable(&workflowsmodel.CreativeWorkflow{}); err != nil {
		t.Fatal(err)
	}
	if _, err := (storageReferenceLookup{store: store}).ListReferences("res-fail"); err == nil {
		t.Fatal("workflow query failure must propagate")
	}
	if _, err := svc.ReleaseUnreferencedResource(context.Background(), "u-ref", "res-fail"); err == nil {
		t.Fatal("workflow query failure must not delete")
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-fail"); err != nil {
		t.Fatalf("resource deleted after workflow query failure: %v", err)
	}

	store = openTestStore(t)
	if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
		ID: "res-fail-hist", UserID: "u-ref", Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "lookup/res-fail-hist.png", MimeType: "image/png", Size: 4,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	svc = storagesvc.NewService(store, storagesvc.ServiceDeps{References: storageReferenceLookup{store: store}})
	if err := store.Migrator().DropTable(&usersdto.UserConfig{}); err != nil {
		t.Fatal(err)
	}
	if _, err := (storageReferenceLookup{store: store}).ListReferences("res-fail-hist"); err == nil {
		t.Fatal("image history query failure must propagate")
	}
	if _, err := svc.ReleaseUnreferencedResource(context.Background(), "u-ref", "res-fail-hist"); err == nil {
		t.Fatal("image history query failure must not delete")
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-fail-hist"); err != nil {
		t.Fatalf("resource deleted after image history query failure: %v", err)
	}
}
