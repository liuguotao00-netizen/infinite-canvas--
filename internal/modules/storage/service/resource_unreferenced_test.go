package service

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"os"
	"testing"
	"time"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	kernel "mfncanvas/internal/platform/kernel"
)

type fakeReferencesError struct{}

func (fakeReferencesError) ListReferences(_ *gorm.DB, _ string) ([]storagedto.StorageObjectRef, error) {
	return nil, errors.New("reference lookup failed")
}

func TestReleaseUnreferencedResourceEnqueuesOutbox(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "rel-user", Role: "user"}}
	svc := localStorageService(t, store, users)
	stored, err := svc.UploadStorageObjectWithProvider(context.Background(), "a.txt", "text/plain", []byte("unique-release"))
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := svc.ReleaseUnreferencedResource(context.Background(), "rel-user", stored.ID)
	if err != nil || outcome != ResourceReleaseDeleted {
		t.Fatalf("outcome=%s err=%v", outcome, err)
	}
	if _, err := storagerepository.NewStore(store).GetResource(stored.ID); err == nil {
		t.Fatal("resource row should be soft-deleted")
	}
	var jobs int64
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Where("resource_id = ?", stored.ID).Count(&jobs).Error; err != nil || jobs == 0 {
		t.Fatalf("deletion outbox jobs=%d err=%v", jobs, err)
	}
	again, err := svc.ReleaseUnreferencedResource(context.Background(), "rel-user", stored.ID)
	if err != nil || again != ResourceReleaseMissing {
		t.Fatalf("repeat outcome=%s err=%v", again, err)
	}
	var jobsAgain int64
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Where("resource_id = ?", stored.ID).Count(&jobsAgain).Error; err != nil || jobsAgain != jobs {
		t.Fatalf("repeat cleanup changed jobs %d -> %d err=%v", jobs, jobsAgain, err)
	}
}

func TestReleaseUnreferencedResourceKeepsReferencedAndQueryFailure(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "keep-user", Role: "user"}}
	svc := localStorageService(t, store, users)
	stored, err := svc.UploadStorageObjectWithProvider(context.Background(), "b.txt", "text/plain", []byte("keep-release"))
	if err != nil {
		t.Fatal(err)
	}
	blocked := NewService(store, ServiceDeps{
		Settings: &fakeSettingsGateway{}, Users: users,
		References: fakeReferences{refs: []storagedto.StorageObjectRef{{Kind: "画布项目", ID: "p1"}}},
		GoAsync:    func(fn func(context.Context)) { fn(context.Background()) },
	})
	outcome, err := blocked.ReleaseUnreferencedResource(context.Background(), "keep-user", stored.ID)
	if err != nil || outcome != ResourceReleaseRetained {
		t.Fatalf("referenced outcome=%s err=%v", outcome, err)
	}
	if _, err := storagerepository.NewStore(store).GetResource(stored.ID); err != nil {
		t.Fatalf("referenced resource deleted: %v", err)
	}

	failing := NewService(store, ServiceDeps{
		Settings: &fakeSettingsGateway{}, Users: users, References: fakeReferencesError{},
		GoAsync: func(fn func(context.Context)) { fn(context.Background()) },
	})
	if _, err := failing.ReleaseUnreferencedResource(context.Background(), "keep-user", stored.ID); err == nil {
		t.Fatal("query failure must not delete")
	}
	if _, err := storagerepository.NewStore(store).GetResource(stored.ID); err != nil {
		t.Fatalf("query failure deleted resource: %v", err)
	}
}

func seedReadyResourceRow(t *testing.T, store *gorm.DB, id, userID, objectKey string) storagedto.Resource {
	t.Helper()
	now := time.Now().UTC()
	resource := storagedto.Resource{
		ID: id, UserID: userID, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", MimeType: "image/png", Size: 4, ObjectKey: objectKey,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := storagerepository.NewStore(store).CreateResource(&resource); err != nil {
		t.Fatalf("seed resource %s: %v", id, err)
	}
	return resource
}

func TestReleaseUnreferencedResourcesSharedOriginalReleasesReferenceOnly(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "shared-user", Role: "user"}}
	svc := localStorageService(t, store, users)
	objectKey := "users/shared-user/image/shared.png"
	if err := PutLocalObject(objectKey, []byte("data")); err != nil {
		t.Fatal(err)
	}
	seedReadyResourceRow(t, store, "res-shared-a", "shared-user", objectKey)
	seedReadyResourceRow(t, store, "res-shared-b", "shared-user", objectKey)

	outcome, err := svc.ReleaseUnreferencedResource(context.Background(), "shared-user", "res-shared-a")
	if err != nil || outcome != ResourceReleaseDeleted {
		t.Fatalf("release first reference outcome=%s err=%v", outcome, err)
	}
	var jobsAfterFirst int64
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Where("resource_id IN ?", []string{"res-shared-a", "res-shared-b"}).Count(&jobsAfterFirst).Error; err != nil || jobsAfterFirst != 0 {
		t.Fatalf("shared original must only release reference without object deletion job: jobs=%d err=%v", jobsAfterFirst, err)
	}
	if _, statErr := os.Stat(mustLocalPath(t, objectKey)); statErr != nil {
		t.Fatalf("shared object must stay until last reference released: %v", statErr)
	}

	outcome, err = svc.ReleaseUnreferencedResource(context.Background(), "shared-user", "res-shared-b")
	if err != nil || outcome != ResourceReleaseDeleted {
		t.Fatalf("release last reference outcome=%s err=%v", outcome, err)
	}
	var jobs []storagemodel.ResourceDeletionJob
	if err := store.Where("resource_id = ?", "res-shared-b").Find(&jobs).Error; err != nil || len(jobs) != 1 {
		t.Fatalf("last unreferenced reference must enqueue one object deletion job: %+v err=%v", jobs, err)
	}
	svc.drainResourceDeletionJobsContext(context.Background(), 10)
	if _, statErr := os.Stat(mustLocalPath(t, objectKey)); !os.IsNotExist(statErr) {
		t.Fatalf("shared object should be deleted after last reference outbox worker: stat err=%v", statErr)
	}
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Where("object_key = ?", objectKey).Count(&jobsAfterFirst).Error; err != nil || jobsAfterFirst != 0 {
		t.Fatalf("completed deletion job must be removed: count=%d err=%v", jobsAfterFirst, err)
	}
}

func TestReleaseUnreferencedResourcesTxBatchIdempotentAndQuotaInvalidated(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "batch-user", Role: "user"}}
	refs := cleanupReferences{"res-batch-ref": {{Kind: "画布版本", ID: "ver-1"}}}
	svc := NewService(store, ServiceDeps{Settings: &fakeSettingsGateway{}, Users: users, References: refs})
	seedReadyResourceRow(t, store, "res-batch-del", "batch-user", "batch-del.png")
	seedReadyResourceRow(t, store, "res-batch-ref", "batch-user", "batch-ref.png")

	usage, err := svc.CachedAccountFileStorageUsage("batch-user")
	if err != nil || usage.UsedBytes != 8 {
		t.Fatalf("prime usage cache: %+v err=%v", usage, err)
	}
	var first ResourceReleaseResult
	err = svc.runtime().WithQuota("batch-user", func() error {
		return store.Transaction(func(tx *gorm.DB) error {
			if err := storagerepository.LockResourceOwnerTx(tx, "batch-user"); err != nil {
				return err
			}
			result, releaseErr := svc.ReleaseUnreferencedResourcesTx(tx, "batch-user", []string{
				"res-batch-del", "res-batch-ref", "res-batch-missing", "res-batch-del",
			})
			if releaseErr != nil {
				return releaseErr
			}
			first = result
			return nil
		})
	})
	if err != nil {
		t.Fatalf("batch release: %v", err)
	}
	if len(first.Deleted) != 1 || first.Deleted[0] != "res-batch-del" ||
		len(first.Retained) != 1 || first.Retained[0] != "res-batch-ref" ||
		len(first.Missing) != 1 || first.Missing[0] != "res-batch-missing" || first.DeletionJobs != 1 {
		t.Fatalf("batch result = %+v", first)
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-batch-del"); err == nil {
		t.Fatal("unreferenced resource row must be soft-deleted")
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-batch-ref"); err != nil {
		t.Fatalf("referenced resource row must remain ready: %v", err)
	}
	// 事务外提交后由装配层失效缓存，配额释放立即可见（仅剩 still-ready 的 4 字节）。
	svc.InvalidateAccountStorageUsage("batch-user")
	usage, err = svc.CachedAccountFileStorageUsage("batch-user")
	if err != nil || usage.UsedBytes != 4 {
		t.Fatalf("quota after release = %+v err=%v", usage, err)
	}
	var jobsBefore int64
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Count(&jobsBefore).Error; err != nil || jobsBefore != 1 {
		t.Fatalf("outbox jobs after first batch=%d err=%v", jobsBefore, err)
	}
	// 幂等重放：已删/仍被引用/不存在都不再产生新作业。
	err = store.Transaction(func(tx *gorm.DB) error {
		second, releaseErr := svc.ReleaseUnreferencedResourcesTx(tx, "batch-user", []string{"res-batch-del", "res-batch-ref", "res-batch-missing"})
		if releaseErr != nil {
			return releaseErr
		}
		if len(second.Deleted) != 0 || len(second.Retained) != 1 || len(second.Missing) != 2 || second.DeletionJobs != 0 {
			t.Fatalf("idempotent replay result = %+v", second)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("idempotent replay: %v", err)
	}
	var jobsAfter int64
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Count(&jobsAfter).Error; err != nil || jobsAfter != jobsBefore {
		t.Fatalf("idempotent replay must not add jobs: before=%d after=%d err=%v", jobsBefore, jobsAfter, err)
	}
}

// TestExpiredCanvasCleanupSkipsForeignResource 验证到期画布/批量回收遇到跨归属资源或空 UserID 资源时，
// 记录日志并跳过而非卡死整个批次，绝不越权删除他人资源，且单资源回收与僵尸清理均显式拒绝空 UserID。
func TestExpiredCanvasCleanupSkipsForeignResource(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "owner-a", Role: "user"}}
	refs := cleanupReferences{"res-a-ref": {{Kind: "画布项目", ID: "canvas-other"}}}
	svc := NewService(store, ServiceDeps{Settings: &fakeSettingsGateway{}, Users: users, References: refs})

	seedReadyResourceRow(t, store, "res-a-free", "owner-a", "owner-a-free.png")
	seedReadyResourceRow(t, store, "res-a-ref", "owner-a", "owner-a-ref.png")
	seedReadyResourceRow(t, store, "res-foreign-b", "owner-b", "owner-b-keep.png")
	seedReadyResourceRow(t, store, "res-empty-owner", "", "orphan-empty-owner.png")

	var batchResult ResourceReleaseResult
	err := svc.runtime().WithQuota("owner-a", func() error {
		return store.Transaction(func(tx *gorm.DB) error {
			if err := storagerepository.LockResourceOwnerTx(tx, "owner-a"); err != nil {
				return err
			}
			var releaseErr error
			batchResult, releaseErr = svc.ReleaseUnreferencedResourcesTx(tx, "owner-a", []string{
				"res-a-free", "res-a-ref", "res-foreign-b", "res-empty-owner", "res-missing",
			})
			return releaseErr
		})
	})
	if err != nil {
		t.Fatalf("foreign or empty-owner resource must not fail batch cleanup: %v", err)
	}
	if len(batchResult.Deleted) != 1 || batchResult.Deleted[0] != "res-a-free" {
		t.Fatalf("deleted = %v, want [res-a-free]", batchResult.Deleted)
	}
	if len(batchResult.Retained) != 1 || batchResult.Retained[0] != "res-a-ref" {
		t.Fatalf("retained = %v, want [res-a-ref]", batchResult.Retained)
	}
	if len(batchResult.SkippedForeign) != 2 || batchResult.SkippedForeign[0] != "res-empty-owner" || batchResult.SkippedForeign[1] != "res-foreign-b" {
		t.Fatalf("skippedForeign = %v, want [res-empty-owner res-foreign-b]", batchResult.SkippedForeign)
	}
	if len(batchResult.Missing) != 1 || batchResult.Missing[0] != "res-missing" {
		t.Fatalf("missing = %v, want [res-missing]", batchResult.Missing)
	}
	// 他人资源与无主资源必须完好无损。
	for _, keptID := range []string{"res-foreign-b", "res-empty-owner", "res-a-ref"} {
		if _, getErr := storagerepository.NewStore(store).GetResource(keptID); getErr != nil {
			t.Fatalf("resource %s must not be deleted: %v", keptID, getErr)
		}
	}
	// 单资源入口：空 UserID 资源与跨用户请求均显式返回 4xx 业务错误，绝不把空 ownerKey 传入配额/事务锁。
	var appErr *kernel.AppError
	if _, err := svc.ReleaseUnreferencedResource(context.Background(), "owner-a", "res-empty-owner"); !errors.As(err, &appErr) || appErr.Status != 400 {
		t.Fatalf("empty owner resource must return 400 AppError, got %v", err)
	}
	if _, err := svc.ReleaseUnreferencedResource(context.Background(), "", "res-empty-owner"); !errors.As(err, &appErr) || appErr.Status != 400 {
		t.Fatalf("empty owner with empty caller must return 400 AppError, got %v", err)
	}
	if _, err := svc.ReleaseUnreferencedResource(context.Background(), "owner-a", "res-foreign-b"); !errors.As(err, &appErr) || appErr.Status != 403 {
		t.Fatalf("foreign resource must return 403 AppError, got %v", err)
	}
	// 僵尸未就绪资源回收：空 UserID 资源被安全跳过，同批合法资源照常清理。
	old := time.Now().UTC().Add(-2 * time.Hour)
	for _, item := range []storagedto.Resource{
		{ID: "res-stale-empty", UserID: "", Kind: "image", Status: storagedto.ResourceStatusPending, Provider: "local", MimeType: "image/png", Size: 4, ObjectKey: "stale-empty.png", CreatedAt: old, UpdatedAt: old},
		{ID: "res-stale-valid", UserID: "owner-a", Kind: "image", Status: storagedto.ResourceStatusPending, Provider: "local", MimeType: "image/png", Size: 4, ObjectKey: "stale-valid.png", CreatedAt: old, UpdatedAt: old},
	} {
		if err := storagerepository.NewStore(store).CreateResource(&item); err != nil {
			t.Fatal(err)
		}
	}
	svc.cleanupStaleUnreadyResourcesContext(context.Background(), 10)
	if _, err := storagerepository.NewStore(store).GetResource("res-stale-empty"); err != nil {
		t.Fatalf("empty-owner stale resource should be skipped safely: %v", err)
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-stale-valid"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("valid stale resource must still be cleaned alongside empty-owner row: err=%v", err)
	}
}

func TestUploadIdempotencyKeyPendingReturnsConflict409(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "pending-idem-user", Role: "user"}}
	svc := localStorageService(t, store, users)
	rawKey := "pending-key-1"
	uploadKey := NormalizedResourceUploadKey(rawKey)
	now := time.Now().UTC()
	if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
		ID: "res-pending-1", UserID: users.actor.ID, Kind: "file", Status: storagedto.ResourceStatusPending,
		Provider: "local", MimeType: "text/plain", Size: 4, ObjectKey: "pending.txt", UploadKey: uploadKey,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	// 同文件正在上传应返回 409 Conflict（非 500）。
	_, err := svc.UploadUserResourceContext(context.Background(), users.actor.ID, "a.txt", "text/plain", []byte("abcd"), rawKey, 0, 0, 0)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 409 {
		t.Fatalf("pending same-file replay should return 409 AppError, got %v", err)
	}
	// 异文件复用 pending 幂等键应返回 409 idempotency_key_conflict。
	_, err = svc.UploadUserResourceContext(context.Background(), users.actor.ID, "a.txt", "text/plain", []byte("abcde"), rawKey, 0, 0, 0)
	if !errors.As(err, &appErr) || appErr.Status != 409 || appErr.Reason != kernel.ReasonIdempotencyKeyConflict {
		t.Fatalf("pending different-file replay should return idempotency conflict, got %v", err)
	}
}
