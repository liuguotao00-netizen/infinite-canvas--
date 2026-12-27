package service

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

func TestCleanupAPICallLogsAdvisoryLockExcludesConcurrentRun(t *testing.T) {
	db := testdb.OpenTestDB(t)
	oldTime := time.Now().UTC().AddDate(0, 0, -30)
	entry := logsdto.ApiCallLog{
		ID:        "log-old-advisory-1",
		UserID:    "user-1",
		Path:      "/v1/test",
		Method:    "POST",
		CreatedAt: oldTime,
	}
	if err := logsrepository.NewStore(db).SaveAPICallLog(entry); err != nil {
		t.Fatalf("seed old api call log: %v", err)
	}

	acquired := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := database.TryWithAdvisoryLock(context.Background(), db, "api-log-cleanup", func(context.Context) error {
			close(acquired)
			<-release
			return nil
		})
		done <- err
	}()
	<-acquired

	// 另一实例持有 api-log-cleanup 咨询锁期间，定时清理应立即静默跳过且不删除数据。
	removedWhileHeld, err := DeleteAPICallLogsOlderThan(db, 14, nil)
	if err != nil {
		t.Fatalf("DeleteAPICallLogsOlderThan while lock held failed: %v", err)
	}
	if removedWhileHeld != 0 {
		t.Fatalf("expected 0 removed while advisory lock held, got %d", removedWhileHeld)
	}

	close(release)
	if err := <-done; err != nil {
		t.Fatalf("lock holder err: %v", err)
	}

	// 锁释放后，定时清理成功删除过期日志。
	removedAfter, err := DeleteAPICallLogsOlderThan(db, 14, nil)
	if err != nil {
		t.Fatalf("DeleteAPICallLogsOlderThan after release failed: %v", err)
	}
	if removedAfter != 1 {
		t.Fatalf("expected 1 removed after release, got %d", removedAfter)
	}
}

type cleanupStructuredRefLookup struct{}

func (cleanupStructuredRefLookup) ListReferences(db *gorm.DB, resourceID string) ([]storagedto.StorageObjectRef, error) {
	byID, err := storagesvc.ListStructuredStorageReferencesBatch(db, []string{resourceID})
	if err != nil {
		return nil, err
	}
	return byID[resourceID], nil
}

func (cleanupStructuredRefLookup) BlockedResourceIDs(db *gorm.DB, resourceIDs []string) (map[string]bool, error) {
	return storagesvc.BlockedResourceIDsTx(context.Background(), db, resourceIDs, storagedto.StorageBlockingReferenceOwnerTypes(), "", nil)
}

func TestCleanupAPICallLogsReleasesDereferencedResourcesAndKeepsReferenced(t *testing.T) {
	db := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	oldTime := now.AddDate(0, 0, -30)
	freshTime := now.Add(-2 * time.Hour)
	userID := "cleanup-rc08-user"

	// 1. 准备 4 个 ready 资源：
	//    - res-orphan: 仅被过期 API 日志引用 -> 清理后必须真实软删并进入 deletion outbox
	//    - res-canvas: 被过期日志 + 画布共同引用 -> 清理后必须保留
	//    - res-official: 被过期日志 + 官方素材共同引用 -> 清理后必须保留
	//    - res-fresh: 被未过期日志引用 -> 清理后必须保留
	for _, id := range []string{"res-orphan", "res-canvas", "res-official", "res-fresh"} {
		res := &storagedto.Resource{
			ID: id, UserID: userID, Kind: "image", Status: storagedto.ResourceStatusReady,
			Provider: "local", ObjectKey: "rc08/" + id + ".png", MimeType: "image/png", Size: 1024,
			CreatedAt: oldTime, UpdatedAt: oldTime,
		}
		if err := storagerepository.NewStore(db).CreateResource(res); err != nil {
			t.Fatalf("seed resource %s: %v", id, err)
		}
	}

	// 2. 写入过期日志（引用 res-orphan / res-canvas / res-official）与未过期日志（引用 res-fresh）。
	logsStore := logsrepository.NewStore(db)
	if err := logsStore.SaveAPICallLog(logsdto.ApiCallLog{
		ID:                    "log-expired-rc08",
		UserID:                userID,
		Path:                  "/v1/images",
		Method:                "POST",
		GenerationContentJSON: `{"references":[{"resourceId":"res-orphan"},{"resourceId":"res-canvas"},{"resourceId":"res-official"}]}`,
		CreatedAt:             oldTime,
		CreatedAtEpoch:        oldTime.Unix(),
	}); err != nil {
		t.Fatalf("seed expired api log: %v", err)
	}
	if err := logsStore.SaveAPICallLog(logsdto.ApiCallLog{
		ID:                    "log-fresh-rc08",
		UserID:                userID,
		Path:                  "/v1/images",
		Method:                "POST",
		GenerationContentJSON: `{"references":[{"resourceId":"res-fresh"}]}`,
		CreatedAt:             freshTime,
		CreatedAtEpoch:        freshTime.Unix(),
	}); err != nil {
		t.Fatalf("seed fresh api log: %v", err)
	}

	// 3. 为 res-canvas 写入画布引用，为 res-official 写入官方素材引用。
	if err := database.SyncResourceReferencesTx(db, storagedto.ResourceReferenceOwnerCanvasProject, "canvas-keep-1", userID, []string{"res-canvas"}, oldTime); err != nil {
		t.Fatalf("seed canvas ref: %v", err)
	}
	if err := database.SyncResourceReferencesTx(db, storagedto.ResourceReferenceOwnerOfficialAsset, "official-keep-1", userID, []string{"res-official"}, oldTime); err != nil {
		t.Fatalf("seed official asset ref: %v", err)
	}

	storageService := storagesvc.NewService(db, storagesvc.ServiceDeps{
		References: cleanupStructuredRefLookup{},
		Runtime:    storageMod.NewRuntime(),
	})

	// 4. 执行定时清理并接入真实 ReleaseUnreferencedResources 回调。
	removed, err := DeleteAPICallLogsOlderThan(db, 14, func(ctx context.Context, uid string, resourceIDs []string) error {
		_, relErr := storageService.ReleaseUnreferencedResources(ctx, uid, resourceIDs)
		return relErr
	})
	if err != nil {
		t.Fatalf("DeleteAPICallLogsOlderThan failed: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}

	// 5. 断言：res-orphan 已软删并登记删除 outbox；其余 3 个资源完整保留。
	if _, err := storagerepository.NewStore(db).GetResource("res-orphan"); err == nil {
		t.Fatal("expected res-orphan to be soft deleted after expired api log cleanup")
	}
	var orphanJobs int64
	if err := db.Table("resource_deletion_jobs").Where("resource_id = ?", "res-orphan").Count(&orphanJobs).Error; err != nil || orphanJobs != 1 {
		t.Fatalf("res-orphan deletion jobs = %d err=%v, want 1", orphanJobs, err)
	}
	for _, keepID := range []string{"res-canvas", "res-official", "res-fresh"} {
		if _, err := storagerepository.NewStore(db).GetResource(keepID); err != nil {
			t.Fatalf("expected referenced resource %s to remain ready, got err=%v", keepID, err)
		}
		var jobs int64
		if err := db.Table("resource_deletion_jobs").Where("resource_id = ?", keepID).Count(&jobs).Error; err != nil || jobs != 0 {
			t.Fatalf("expected 0 deletion jobs for %s, got %d err=%v", keepID, jobs, err)
		}
	}
}
