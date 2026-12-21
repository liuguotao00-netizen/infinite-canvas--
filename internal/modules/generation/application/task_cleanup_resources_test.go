package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/database"
	taskstate "mfncanvas/internal/shared/taskstate"
)

type cleanupRefLookup struct {
	store *gorm.DB
	fail  error
	extra []storagedto.StorageObjectRef
}

func (l cleanupRefLookup) ListReferences(resourceID string) ([]storagedto.StorageObjectRef, error) {
	if l.fail != nil {
		return nil, l.fail
	}
	if len(l.extra) > 0 {
		return l.extra, nil
	}
	var refs []storagedto.StorageObjectRef
	like := "%resource:" + resourceID + "%"
	var projects []canvasmodel.CanvasProject
	if err := l.store.Where("project_data LIKE ?", like).Find(&projects).Error; err != nil {
		return nil, err
	}
	for _, item := range projects {
		refs = append(refs, storagedto.StorageObjectRef{Kind: "画布项目", ID: item.ID, Title: item.OwnerKey})
	}
	var assets []usersdto.Asset
	if err := l.store.Where("payload LIKE ? OR cover_url LIKE ?", like, like).Find(&assets).Error; err != nil {
		return nil, err
	}
	for _, item := range assets {
		refs = append(refs, storagedto.StorageObjectRef{Kind: "素材", ID: item.ID, Title: item.Title})
	}
	taskRefs, err := generationrepository.NewStore(l.store).ListStorageObjectReferences(resourceID)
	if err != nil {
		return nil, err
	}
	return append(refs, taskRefs...), nil
}

func seedCleanupResource(t *testing.T, store *gorm.DB, id, userID string) {
	t.Helper()
	now := time.Now().UTC()
	resource := &storagedto.Resource{
		ID: id, UserID: userID, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "cleanup/" + id + ".png", MimeType: "image/png", Size: 4,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := storagerepository.NewStore(store).CreateResource(resource); err != nil {
		t.Fatal(err)
	}
}

func cleanupStorageService(store *gorm.DB, lookup storagesvc.ReferenceLookup) storagesvc.Service {
	return storagesvc.NewService(store, storagesvc.ServiceDeps{References: lookup})
}

func cleanupGenerationService(store *gorm.DB, storageSvc storagesvc.Service) Service {
	return New(store, Deps{
		Storage: StorageDeps{
			ReleaseUnreferencedResource: func(ctx context.Context, userID, resourceID string) (bool, error) {
				outcome, err := storageSvc.ReleaseUnreferencedResource(ctx, userID, resourceID)
				if err != nil {
					return false, err
				}
				return outcome == storagesvc.ResourceReleaseRetained, nil
			},
		},
	})
}

func seedHiddenImageTask(t *testing.T, store *gorm.DB, id, resourceID string) generationdto.Task {
	t.Helper()
	task := generationdto.Task{
		ID: id, UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusSucceeded,
		Prompt: "keep-receipt", ResultJSON: `{"media":[{"storageKey":"resource:` + resourceID + `"}]}`,
		IdempotencyKey: id, RequestHash: id,
	}
	if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	if err := generationrepository.NewStore(store).HideTaskForUser("u1", id); err != nil {
		t.Fatal(err)
	}
	return task
}

func TestHiddenTaskCleanupKeepsCanvasAssetAndHistoryReferences(t *testing.T) {
	store := database.OpenTestDB(t)
	seedCleanupResource(t, store, "res-canvas", "u1")
	seedCleanupResource(t, store, "res-asset", "u1")
	seedCleanupResource(t, store, "res-history", "u1")
	seedHiddenImageTask(t, store, "task-canvas", "res-canvas")
	seedHiddenImageTask(t, store, "task-asset", "res-asset")
	seedHiddenImageTask(t, store, "task-history", "res-history")
	if err := store.Create(&canvasmodel.CanvasProject{
		OwnerKey: "u1", ID: "p-keep", ProjectData: `{"src":"resource:res-canvas"}`,
		CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&usersdto.Asset{
		ID: "asset-keep", UserID: "u1", Title: "keep", Payload: `{"storageKey":"resource:res-asset"}`,
		CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}).Error; err != nil {
		t.Fatal(err)
	}
	visible := generationdto.Task{
		ID: "task-visible-history", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusSucceeded,
		ResultJSON: `{"media":[{"storageKey":"resource:res-history"}]}`,
	}
	if err := generationrepository.NewStore(store).CreateTask(&visible); err != nil {
		t.Fatal(err)
	}
	if err := generationrepository.NewStore(store).UpsertImageGenerationLogs("u1", []generationdto.ImageGenerationLog{{
		ID: "hist-1", TaskID: visible.ID, ImageID: "res-history", Status: "succeeded",
		PayloadJSON: `{"storageKey":"resource:res-history"}`, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}}); err != nil {
		t.Fatal(err)
	}

	svc := cleanupGenerationService(store, cleanupStorageService(store, cleanupRefLookup{store: store}))
	svc.cleanupTaskContentsOnce(context.Background(), time.Now())
	for _, id := range []string{"res-canvas", "res-asset", "res-history"} {
		if _, err := storagerepository.NewStore(store).GetResource(id); err != nil {
			t.Fatalf("referenced resource %s deleted: %v", id, err)
		}
	}
}

func TestHiddenTaskCleanupEnqueuesUniqueResourceAndIsIdempotent(t *testing.T) {
	store := database.OpenTestDB(t)
	seedCleanupResource(t, store, "res-unique", "u1")
	seedHiddenImageTask(t, store, "task-unique", "res-unique")
	svc := cleanupGenerationService(store, cleanupStorageService(store, cleanupRefLookup{store: store}))
	svc.cleanupTaskContentsOnce(context.Background(), time.Now())

	got, err := generationrepository.NewStore(store).GetTask("task-unique")
	if err != nil || got == nil || got.ContentPurgedAt == nil || got.ResultJSON != "" || got.IdempotencyKey != "task-unique" {
		t.Fatalf("purged receipt=%+v err=%v", got, err)
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-unique"); err == nil {
		t.Fatal("unique resource should enter deletion")
	}
	var jobs int64
	if err := store.Model(&storagedto.ResourceDeletionJob{}).Where("resource_id = ?", "res-unique").Count(&jobs).Error; err != nil || jobs == 0 {
		t.Fatalf("outbox jobs=%d err=%v", jobs, err)
	}
	var tasks int64
	if err := store.Model(&generationdto.Task{}).Count(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	svc.cleanupTaskContentsOnce(context.Background(), time.Now())
	var tasksAgain, jobsAgain int64
	if err := store.Model(&generationdto.Task{}).Count(&tasksAgain).Error; err != nil || tasksAgain != tasks {
		t.Fatalf("repeat cleanup changed task count %d -> %d err=%v", tasks, tasksAgain, err)
	}
	if err := store.Model(&storagedto.ResourceDeletionJob{}).Where("resource_id = ?", "res-unique").Count(&jobsAgain).Error; err != nil || jobsAgain != jobs {
		t.Fatalf("repeat cleanup changed jobs %d -> %d err=%v", jobs, jobsAgain, err)
	}
}

func TestHiddenTaskCleanupQueryFailureDoesNotDeleteAndRetries(t *testing.T) {
	store := database.OpenTestDB(t)
	seedCleanupResource(t, store, "res-retry", "u1")
	seedHiddenImageTask(t, store, "task-retry", "res-retry")
	failing := cleanupStorageService(store, cleanupRefLookup{store: store, fail: errors.New("lookup down")})
	svc := cleanupGenerationService(store, failing)
	svc.cleanupTaskContentsOnce(context.Background(), time.Now())

	got, _ := generationrepository.NewStore(store).GetTask("task-retry")
	if got == nil || got.ContentPurgedAt == nil {
		t.Fatalf("content should still purge independently: %+v", got)
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-retry"); err != nil {
		t.Fatalf("query failure deleted resource: %v", err)
	}
	pending, err := generationrepository.NewStore(store).ListPendingTaskResourceCleanup(10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending=%+v err=%v", pending, err)
	}

	okSvc := cleanupGenerationService(store, cleanupStorageService(store, cleanupRefLookup{store: store}))
	okSvc.cleanupTaskContentsOnce(context.Background(), time.Now())
	if _, err := storagerepository.NewStore(store).GetResource("res-retry"); err == nil {
		t.Fatal("retry should release unique resource")
	}
	pending, err = generationrepository.NewStore(store).ListPendingTaskResourceCleanup(10)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending after retry=%+v err=%v", pending, err)
	}
}

func TestExpiredDraftCleanupReleasesUniqueResource(t *testing.T) {
	store := database.OpenTestDB(t)
	seedCleanupResource(t, store, "res-draft", "u1")
	expired := time.Now().Add(-time.Minute)
	task := generationdto.Task{
		ID: "draft-res", UserID: "u1", Type: "canvas_text", Status: taskstate.TaskStatusSucceeded,
		ExecutionKind: generationdto.ExecutionKindAgentDraft, ContentExpiresAt: &expired,
		ResultJSON: `{"draft":{"cover":"resource:res-draft"}}`, TextDraft: "secret",
	}
	if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	svc := cleanupGenerationService(store, cleanupStorageService(store, cleanupRefLookup{store: store}))
	svc.cleanupTaskContentsOnce(context.Background(), time.Now())
	got, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if got == nil || got.ContentPurgedAt == nil || got.TextDraft != "" {
		t.Fatalf("draft purge=%+v", got)
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-draft"); err == nil {
		t.Fatal("expired draft unique resource should be released")
	}
}
