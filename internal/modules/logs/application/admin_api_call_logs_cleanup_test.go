package application

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsrepository "mfncanvas/internal/modules/logs/repository"
	storageMod "mfncanvas/internal/modules/storage"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/database"
)

type adminCleanupStructuredRefLookup struct{}

func (adminCleanupStructuredRefLookup) ListReferences(db *gorm.DB, resourceID string) ([]storagedto.StorageObjectRef, error) {
	byID, err := storagesvc.ListStructuredStorageReferencesBatch(db, []string{resourceID})
	if err != nil {
		return nil, err
	}
	return byID[resourceID], nil
}

func (adminCleanupStructuredRefLookup) BlockedResourceIDs(db *gorm.DB, resourceIDs []string) (map[string]bool, error) {
	return storagesvc.BlockedResourceIDsTx(context.Background(), db, resourceIDs, storagedto.StorageBlockingReferenceOwnerTypes(), "", nil)
}

func TestAdminDeleteAPICallLogsReleasesDereferencedResourcesAndKeepsReferenced(t *testing.T) {
	db := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	oldTime := now.AddDate(0, 0, -30)
	userID := "admin-cleanup-u1"

	for _, id := range []string{"admin-res-orphan", "admin-res-canvas", "admin-res-official"} {
		res := &storagedto.Resource{
			ID: id, UserID: userID, Kind: "image", Status: storagedto.ResourceStatusReady,
			Provider: "local", ObjectKey: "rc08-admin/" + id + ".png", MimeType: "image/png", Size: 512,
			CreatedAt: oldTime, UpdatedAt: oldTime,
		}
		if err := storagerepository.NewStore(db).CreateResource(res); err != nil {
			t.Fatalf("seed resource %s: %v", id, err)
		}
	}
	if err := logsrepository.NewStore(db).SaveAPICallLog(logsdto.ApiCallLog{
		ID:                    "admin-log-expired-1",
		UserID:                userID,
		Path:                  "/v1/images",
		Method:                "POST",
		GenerationContentJSON: `{"references":[{"resourceId":"admin-res-orphan"},{"resourceId":"admin-res-canvas"},{"resourceId":"admin-res-official"}]}`,
		CreatedAt:             oldTime,
		CreatedAtEpoch:        oldTime.Unix(),
	}); err != nil {
		t.Fatalf("seed expired api log: %v", err)
	}
	if err := database.SyncResourceReferencesTx(db, storagedto.ResourceReferenceOwnerCanvasProject, "admin-canvas-1", userID, []string{"admin-res-canvas"}, oldTime); err != nil {
		t.Fatalf("seed canvas ref: %v", err)
	}
	if err := database.SyncResourceReferencesTx(db, storagedto.ResourceReferenceOwnerOfficialAsset, "admin-official-1", userID, []string{"admin-res-official"}, oldTime); err != nil {
		t.Fatalf("seed official asset ref: %v", err)
	}

	storageService := storagesvc.NewService(db, storagesvc.ServiceDeps{
		References: adminCleanupStructuredRefLookup{},
		Runtime:    storageMod.NewRuntime(),
	})
	svc := New(db, Deps{}).WithReleaseUnreferencedResources(func(ctx context.Context, uid string, resourceIDs []string) error {
		_, err := storageService.ReleaseUnreferencedResources(ctx, uid, resourceIDs)
		return err
	})

	removed, err := svc.AdminDeleteAPICallLogs(context.Background(), Actor{ID: "admin-1", Role: "admin"}, 14)
	if err != nil {
		t.Fatalf("AdminDeleteAPICallLogs failed: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if _, err := storagerepository.NewStore(db).GetResource("admin-res-orphan"); err == nil {
		t.Fatal("expected admin-res-orphan to be soft deleted")
	}
	var jobs int64
	if err := db.Table("resource_deletion_jobs").Where("resource_id = ?", "admin-res-orphan").Count(&jobs).Error; err != nil || jobs != 1 {
		t.Fatalf("admin-res-orphan deletion jobs = %d err=%v, want 1", jobs, err)
	}
	for _, keepID := range []string{"admin-res-canvas", "admin-res-official"} {
		if _, err := storagerepository.NewStore(db).GetResource(keepID); err != nil {
			t.Fatalf("expected referenced resource %s to remain ready: %v", keepID, err)
		}
	}
}
