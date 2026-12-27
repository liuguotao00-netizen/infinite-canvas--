package service

import (
	"context"
	"errors"
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/config"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
)

type cleanupReferences map[string][]storagedto.StorageObjectRef

func (r cleanupReferences) ListReferences(_ *gorm.DB, resourceID string) ([]storagedto.StorageObjectRef, error) {
	return r[resourceID], nil
}

func newCleanupTestService(t *testing.T, store *gorm.DB, users *fakeStorageUsers, refs ReferenceLookup) Service {
	t.Helper()
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	return NewService(store, ServiceDeps{
		Settings:     &fakeSettingsGateway{},
		Users:        users,
		References:   refs,
		OutboundPool: pool,
		GoAsync:      func(fn func(context.Context)) { fn(context.Background()) },
	})
}

func createStaleResource(t *testing.T, store *gorm.DB, resource storagedto.Resource) storagedto.Resource {
	t.Helper()
	now := time.Now().UTC()
	if resource.Kind == "" {
		resource.Kind = "image"
	}
	if resource.MimeType == "" {
		resource.MimeType = "image/png"
	}
	if resource.CreatedAt.IsZero() {
		resource.CreatedAt = now.Add(-2 * time.Hour)
	}
	if resource.UpdatedAt.IsZero() {
		resource.UpdatedAt = now.Add(-2 * time.Hour)
	}
	if err := storagerepository.NewStore(store).CreateResource(&resource); err != nil {
		t.Fatal(err)
	}
	return resource
}

func TestStaleUnreadyCleanupClaimFailsAfterResourceReady(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "cleanup-ready-user", Role: "user"}}
	svc := newCleanupTestService(t, store, users, fakeReferences{})
	objectKey := "users/cleanup-ready-user/image/race.png"
	if err := PutLocalObject(objectKey, []byte("data")); err != nil {
		t.Fatal(err)
	}
	resource := createStaleResource(t, store, storagedto.Resource{
		ID: "res-cleanup-ready", UserID: users.actor.ID, Status: storagedto.ResourceStatusPending,
		Provider: "local", ObjectKey: objectKey, Size: 4,
	})
	cutoff := time.Now().UTC().Add(-time.Hour)
	stale, err := storagerepository.NewStore(store).ListStaleUnreadyResources(cutoff, time.Time{}, "", 10)
	if err != nil || len(stale) != 1 {
		t.Fatalf("stale = %#v err=%v", stale, err)
	}
	// 模拟清理已选中 pending 资源后，上传完成把同一行推进为 ready。
	if err := store.Model(&storagemodel.Resource{}).Where("id = ?", resource.ID).Updates(map[string]any{
		"status": storagedto.ResourceStatusReady, "updated_at": time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	jobs, err := svc.buildResourceDeletionJobs(stale)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := storagerepository.NewStore(store).ClaimStaleUnreadyResourceWithJobs(resource.ID, cutoff, time.Now().UTC(), jobs)
	if err != nil || claimed {
		t.Fatalf("claim after ready must fail: claimed=%v err=%v", claimed, err)
	}
	stored, err := storagerepository.NewStore(store).GetResource(resource.ID)
	if err != nil || stored.Status != storagedto.ResourceStatusReady {
		t.Fatalf("ready resource must be preserved: %#v err=%v", stored, err)
	}
	if _, statErr := os.Stat(mustLocalPath(t, objectKey)); statErr != nil {
		t.Fatalf("ready resource object must be preserved: %v", statErr)
	}
	var jobCount int64
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Where("resource_id = ?", resource.ID).Count(&jobCount).Error; err != nil || jobCount != 0 {
		t.Fatalf("rejected claim must not enqueue deletion jobs: count=%d err=%v", jobCount, err)
	}
}

func TestStaleUnreadyCleanupSkipsActiveUploadAndReferencedResources(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "cleanup-skip-user", Role: "user"}}
	refs := cleanupReferences{"res-cleanup-ref": {{Kind: "canvas", ID: "canvas-1"}}}
	svc := newCleanupTestService(t, store, users, refs)
	keys := map[string]string{
		"res-cleanup-active": "users/cleanup-skip-user/image/active.png",
		"res-cleanup-ref":    "users/cleanup-skip-user/image/ref.png",
		"res-cleanup-free":   "users/cleanup-skip-user/image/free.png",
	}
	for _, id := range []string{"res-cleanup-active", "res-cleanup-ref", "res-cleanup-free"} {
		if err := PutLocalObject(keys[id], []byte("data")); err != nil {
			t.Fatal(err)
		}
		createStaleResource(t, store, storagedto.Resource{
			ID: id, UserID: users.actor.ID, Status: storagedto.ResourceStatusPending,
			Provider: "local", ObjectKey: keys[id], Size: 4,
		})
	}
	now := time.Now().UTC()
	if err := store.Create(&storagemodel.UploadReservation{
		ID: "upl-active", UserID: users.actor.ID, Size: 4, ReservedBytes: 4, Day: now.Format("2006-01-02"),
		Kind: storagedto.UploadReservationChunk, Status: storagedto.UploadReservationStatusActive,
		ExpiresAt: now.Add(time.Hour).Format(time.RFC3339), ResourceID: "res-cleanup-active", CreatedAt: now.Format(time.RFC3339),
	}).Error; err != nil {
		t.Fatal(err)
	}
	svc.cleanupStaleUnreadyResourcesContext(context.Background(), 10)
	// 活跃上传关联与业务引用都阻止清理，且必须先于删除保持原状。
	for _, id := range []string{"res-cleanup-active", "res-cleanup-ref"} {
		stored, err := storagerepository.NewStore(store).GetResource(id)
		if err != nil || stored.Status != storagedto.ResourceStatusPending {
			t.Fatalf("%s must remain pending: %#v err=%v", id, stored, err)
		}
		if _, statErr := os.Stat(mustLocalPath(t, keys[id])); statErr != nil {
			t.Fatalf("%s object must remain: %v", id, statErr)
		}
	}
	if _, err := storagerepository.NewStore(store).GetResource("res-cleanup-free"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("unreferenced stale resource should be soft deleted, err=%v", err)
	}
	if _, statErr := os.Stat(mustLocalPath(t, keys["res-cleanup-free"])); !os.IsNotExist(statErr) {
		t.Fatalf("unreferenced stale object should be cleaned, stat err=%v", statErr)
	}
	// 上传结束后不再活跃，下一次清理可正常认领并同步删除对象。
	if err := store.Model(&storagemodel.UploadReservation{}).Where("id = ?", "upl-active").Updates(map[string]any{
		"status": storagedto.UploadReservationStatusReleased,
	}).Error; err != nil {
		t.Fatal(err)
	}
	svc.cleanupStaleUnreadyResourcesContext(context.Background(), 10)
	if _, err := storagerepository.NewStore(store).GetResource("res-cleanup-active"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("released upload resource should be cleaned, err=%v", err)
	}
	if _, statErr := os.Stat(mustLocalPath(t, keys["res-cleanup-active"])); !os.IsNotExist(statErr) {
		t.Fatalf("released upload object should be cleaned, stat err=%v", statErr)
	}
}

func TestStaleUnreadyCleanupLocalDeletionFailureKeepsRetryableJob(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "cleanup-retry-user", Role: "user"}}
	svc := newCleanupTestService(t, store, users, fakeReferences{})
	objectKey := "users/cleanup-retry-user/image/blocked.png"
	objectPath := mustLocalPath(t, objectKey)
	if err := os.MkdirAll(objectPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(objectPath, "child"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	resource := createStaleResource(t, store, storagedto.Resource{
		ID: "res-cleanup-retry", UserID: users.actor.ID, Status: storagedto.ResourceStatusPending,
		Provider: "local", ObjectKey: objectKey, Size: 4,
	})
	svc.cleanupStaleUnreadyResourcesContext(context.Background(), 10)
	var raw storagemodel.Resource
	if err := store.Where("id = ?", resource.ID).First(&raw).Error; err != nil || raw.Status != storagedto.ResourceStatusDeleted {
		t.Fatalf("resource should be claimed as deleted: %#v err=%v", raw, err)
	}
	var jobs []storagemodel.ResourceDeletionJob
	if err := store.Where("resource_id = ?", resource.ID).Find(&jobs).Error; err != nil || len(jobs) != 1 {
		t.Fatalf("failed local deletion must retain one retry job: %#v err=%v", jobs, err)
	}
	if jobs[0].Status != storagedto.ResourceDeletionStatusPending || jobs[0].Attempts < 1 || jobs[0].LastError == "" || !jobs[0].NextAttemptAt.After(time.Now().UTC()) {
		t.Fatalf("retry job state = %#v", jobs[0])
	}
	if _, statErr := os.Stat(objectPath); statErr != nil {
		t.Fatalf("failed deletion must keep local path for retry: %v", statErr)
	}
	// 修复本地对象后按同一删除任务重试完成，无需重新认领资源。
	if err := os.RemoveAll(objectPath); err != nil {
		t.Fatal(err)
	}
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Where("id = ?", jobs[0].ID).Updates(map[string]any{
		"next_attempt_at": time.Now().UTC().Add(-time.Second),
	}).Error; err != nil {
		t.Fatal(err)
	}
	svc.drainResourceDeletionJobsContext(context.Background(), 10)
	var remaining int64
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Where("resource_id = ?", resource.ID).Count(&remaining).Error; err != nil || remaining != 0 {
		t.Fatalf("retried deletion job should complete, remaining=%d err=%v", remaining, err)
	}
}

func TestStaleUnreadyCleanupConcurrentWithUploadOnlyOneWins(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "cleanup-race-user", Role: "user"}}
	svc := newCleanupTestService(t, store, users, fakeReferences{})
	for index := 0; index < 6; index++ {
		id := "res-cleanup-race-" + string(rune('a'+index))
		objectKey := "users/cleanup-race-user/image/" + id + ".png"
		if err := PutLocalObject(objectKey, []byte("data")); err != nil {
			t.Fatal(err)
		}
		createStaleResource(t, store, storagedto.Resource{
			ID: id, UserID: users.actor.ID, Status: storagedto.ResourceStatusPending,
			Provider: "local", ObjectKey: objectKey, Size: 4,
		})
		start := make(chan struct{})
		var wg sync.WaitGroup
		var uploadRows int64
		var uploadErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			svc.cleanupStaleUnreadyResourcesContext(context.Background(), 16)
		}()
		go func() {
			defer wg.Done()
			<-start
			// 模拟上传完成的条件推进：只有资源仍为 pending 时才能转 ready。
			result := store.Model(&storagemodel.Resource{}).
				Where("id = ? AND status = ?", id, storagedto.ResourceStatusPending).
				Updates(map[string]any{"status": storagedto.ResourceStatusReady, "updated_at": time.Now().UTC()})
			uploadRows, uploadErr = result.RowsAffected, result.Error
		}()
		close(start)
		wg.Wait()
		if uploadErr != nil {
			t.Fatalf("upload promotion err=%v", uploadErr)
		}
		if uploadRows == 1 {
			stored, err := storagerepository.NewStore(store).GetResource(id)
			if err != nil || stored.Status != storagedto.ResourceStatusReady {
				t.Fatalf("upload won but resource not ready: %#v err=%v", stored, err)
			}
			if _, statErr := os.Stat(mustLocalPath(t, objectKey)); statErr != nil {
				t.Fatalf("upload winner object must be preserved: %v", statErr)
			}
			continue
		}
		var raw storagemodel.Resource
		if err := store.Where("id = ?", id).First(&raw).Error; err != nil || raw.Status != storagedto.ResourceStatusDeleted {
			t.Fatalf("cleanup should win exclusively: rows=%d raw=%#v err=%v", uploadRows, raw, err)
		}
		if _, statErr := os.Stat(mustLocalPath(t, objectKey)); !os.IsNotExist(statErr) {
			t.Fatalf("cleanup winner object must be removed: %v", statErr)
		}
	}
}

func TestStaleUnreadyCleanupCloudDeletionRetriesAndCompletes(t *testing.T) {
	withTempDataDir(t)
	withTestEncryptionKey(t)
	previousHosts := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = previousHosts })
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "cleanup-cloud-user", Role: "user"}}

	var deleteCount atomic.Int32
	var deletedPath atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.Method {
		case http.MethodDelete:
			deletedPath.Store(request.URL.Path)
			if deleteCount.Add(1) == 1 {
				writer.Header().Set("Content-Type", "application/xml")
				writer.WriteHeader(http.StatusForbidden)
				_, _ = writer.Write([]byte("<Error><Code>AccessDenied</Code><Message>denied</Message></Error>"))
				return
			}
			writer.WriteHeader(http.StatusNoContent)
		default:
			writer.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(server.Close)

	provider := storagedto.StorageProvider{
		Type: storagedto.StorageProviderTypeS3, Vendor: storagedto.StorageVendorS3, Name: "cleanup-s3",
		Endpoint: server.URL, Region: "us-east-1", Bucket: "media", PathStyle: true, S3Preset: "custom",
		AccessKeyID: "AKID", SecretAccessKey: "SECRET", Enabled: true,
	}
	if err := SyncPlatformStorageLocationsTx(store, storagedto.PrivateStorageSetting{Providers: []storagedto.StorageProvider{provider}}); err != nil {
		t.Fatalf("sync location: %v", err)
	}
	var location struct{ ID string }
	if err := store.Table("storage_locations").Select("id").Where("provider = ?", "s3").First(&location).Error; err != nil {
		t.Fatalf("load location: %v", err)
	}
	resource := createStaleResource(t, store, storagedto.Resource{
		ID: "res-cleanup-cloud", UserID: users.actor.ID, Status: storagedto.ResourceStatusFailed,
		Provider: "s3", Endpoint: server.URL, Bucket: "media", StorageSettingID: location.ID,
		ObjectKey: "tenant/cleanup-cloud.png", Size: 4,
	})
	svc := newCleanupTestService(t, store, users, fakeReferences{})
	svc.cleanupStaleUnreadyResourcesContext(context.Background(), 10)
	if deleteCount.Load() != 1 {
		t.Fatalf("first cloud delete attempts = %d, want 1", deleteCount.Load())
	}
	if path, _ := deletedPath.Load().(string); !strings.Contains(path, "cleanup-cloud.png") {
		t.Fatalf("cloud deletion path = %q", path)
	}
	if _, err := storagerepository.NewStore(store).GetResource(resource.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cloud stale resource should be soft deleted, err=%v", err)
	}
	var jobs []storagemodel.ResourceDeletionJob
	if err := store.Where("resource_id = ?", resource.ID).Find(&jobs).Error; err != nil || len(jobs) != 1 {
		t.Fatalf("cloud deletion failure must retain retry job: %#v err=%v", jobs, err)
	}
	if jobs[0].Status != storagedto.ResourceDeletionStatusPending || jobs[0].Attempts < 1 || jobs[0].LastError == "" {
		t.Fatalf("cloud retry job state = %#v", jobs[0])
	}
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Where("id = ?", jobs[0].ID).Updates(map[string]any{
		"next_attempt_at": time.Now().UTC().Add(-time.Second),
	}).Error; err != nil {
		t.Fatal(err)
	}
	svc.drainResourceDeletionJobsContext(context.Background(), 10)
	if deleteCount.Load() != 2 {
		t.Fatalf("cloud retry delete attempts = %d, want 2", deleteCount.Load())
	}
	var remaining int64
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Where("resource_id = ?", resource.ID).Count(&remaining).Error; err != nil || remaining != 0 {
		t.Fatalf("cloud deletion retry should complete, remaining=%d err=%v", remaining, err)
	}
}

func TestUploadIdempotencyKeyRejectsDifferentFileIdentity(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "idem-identity-user", Role: "user"}}
	svc := newCleanupTestService(t, store, users, fakeReferences{})
	first, err := svc.UploadUserResourceContext(context.Background(), users.actor.ID, "a.txt", "text/plain", []byte("abcd"), "same-idem-key", 0, 0, 0)
	if err != nil {
		t.Fatalf("initial upload: %v", err)
	}
	again, err := svc.UploadUserResourceContext(context.Background(), users.actor.ID, "a.txt", "text/plain", []byte("abcd"), "same-idem-key", 0, 0, 0)
	if err != nil || again.ID != first.ID {
		t.Fatalf("same identity replay = %#v err=%v", again, err)
	}
	for _, testCase := range []struct {
		name     string
		mimeType string
		data     []byte
	}{
		{name: "different size", mimeType: "text/plain", data: []byte("abcde")},
		{name: "different mime", mimeType: "text/csv", data: []byte("abcd")},
	} {
		_, conflictErr := svc.UploadUserResourceContext(context.Background(), users.actor.ID, "a.txt", testCase.mimeType, testCase.data, "same-idem-key", 0, 0, 0)
		var appErr *kernel.AppError
		if !errors.As(conflictErr, &appErr) || appErr.Reason != kernel.ReasonIdempotencyKeyConflict || appErr.Status != 409 {
			t.Fatalf("%s conflict err = %v", testCase.name, conflictErr)
		}
	}
	var resourceCount int64
	if err := store.Model(&storagemodel.Resource{}).Where("user_id = ?", users.actor.ID).Count(&resourceCount).Error; err != nil || resourceCount != 1 {
		t.Fatalf("conflicting idempotent uploads must not create resources: count=%d err=%v", resourceCount, err)
	}
}

func TestUploadSessionLimitRejectsExcessAndRecoversAfterCleanup(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "session-limit-user", Role: "user"}}
	policy := DefaultRuntimePolicy()
	policy.Resource.ResourceUploadMB = 999
	policy.Resource.DailyUploadMB = 100000
	policy.Resource.StoredFileGB = 1
	svc := NewService(store, ServiceDeps{
		Settings: &fakeSettingsGateway{runtime: policy},
		Users:    users,
		GoAsync:  func(fn func(context.Context)) { fn(context.Background()) },
	})
	for index := 0; index < UploadMaxActiveSessions; index++ {
		if _, err := svc.CreateUploadSession(context.Background(), CreateUploadSessionRequest{
			Size: 4, Filename: "limit.bin", ContentType: "application/octet-stream",
		}); err != nil {
			t.Fatalf("session %d: %v", index, err)
		}
	}
	_, err := svc.CreateUploadSession(context.Background(), CreateUploadSessionRequest{
		Size: 4, Filename: "limit.bin", ContentType: "application/octet-stream",
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonUploadSessionLimit || appErr.Status != 429 {
		t.Fatalf("excess upload session err = %v", err)
	}
	svc.CleanupExpiredUploadSessionsContext(context.Background(), time.Now().UTC().Add(UploadReservationTTL+time.Minute))
	if _, err := svc.CreateUploadSession(context.Background(), CreateUploadSessionRequest{
		Size: 4, Filename: "limit-recovered.bin", ContentType: "application/octet-stream",
	}); err != nil {
		t.Fatalf("session after cleanup: %v", err)
	}
}

func mustLocalPath(t *testing.T, objectKey string) string {
	t.Helper()
	path, err := LocalObjectPath(objectKey)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

type hookReferences struct {
	mu     sync.Mutex
	calls  int
	refs   map[string][]storagedto.StorageObjectRef
	onCall func(call int)
}

func (r *hookReferences) ListReferences(_ *gorm.DB, resourceID string) ([]storagedto.StorageObjectRef, error) {
	r.mu.Lock()
	r.calls++
	call := r.calls
	hook := r.onCall
	items := append([]storagedto.StorageObjectRef(nil), r.refs[resourceID]...)
	r.mu.Unlock()
	if hook != nil {
		hook(call)
	}
	return items, nil
}

func (r *hookReferences) setRefs(resourceID string, refs []storagedto.StorageObjectRef) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.refs == nil {
		r.refs = map[string][]storagedto.StorageObjectRef{}
	}
	r.refs[resourceID] = refs
}

func TestStaleUnreadyCleanupAdvancesPastReferencedPrefix(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "cleanup-queue-user", Role: "user"}}
	refs := cleanupReferences{}
	old := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	var lastID string
	for index := 0; index < 65; index++ {
		id := fmt.Sprintf("res-cleanup-queue-%02d", index)
		key := fmt.Sprintf("users/cleanup-queue-user/image/%s.png", id)
		if err := PutLocalObject(key, []byte("data")); err != nil {
			t.Fatal(err)
		}
		createStaleResource(t, store, storagedto.Resource{
			ID: id, UserID: users.actor.ID, Status: storagedto.ResourceStatusPending,
			Provider: "local", ObjectKey: key, Size: 4, UpdatedAt: old,
		})
		if index < 64 {
			refs[id] = []storagedto.StorageObjectRef{{Kind: "canvas", ID: "canvas-ref-" + id}}
		} else {
			lastID = id
		}
	}
	svc := newCleanupTestService(t, store, users, refs)
	svc.cleanupStaleUnreadyResourcesContext(context.Background(), 64)
	for index := 0; index < 64; index++ {
		id := fmt.Sprintf("res-cleanup-queue-%02d", index)
		stored, err := storagerepository.NewStore(store).GetResource(id)
		if err != nil || stored.Status != storagedto.ResourceStatusPending {
			t.Fatalf("referenced prefix %s must be retained: %#v err=%v", id, stored, err)
		}
		if _, statErr := os.Stat(mustLocalPath(t, fmt.Sprintf("users/cleanup-queue-user/image/%s.png", id))); statErr != nil {
			t.Fatalf("referenced prefix %s object must remain: %v", id, statErr)
		}
	}
	if _, err := storagerepository.NewStore(store).GetResource(lastID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("65th unreferenced stale resource must be cleaned despite referenced prefix: err=%v", err)
	}
	if _, statErr := os.Stat(mustLocalPath(t, fmt.Sprintf("users/cleanup-queue-user/image/%s.png", lastID))); !os.IsNotExist(statErr) {
		t.Fatalf("65th stale object must be removed: stat err=%v", statErr)
	}
	var jobs []storagemodel.ResourceDeletionJob
	if err := store.Where("resource_id = ?", lastID).Find(&jobs).Error; err != nil || len(jobs) != 0 {
		t.Fatalf("deleted queue resource should have completed deletion job queue: jobs=%d err=%v", len(jobs), err)
	}
}

func TestStaleUnreadyCleanupFinalReferenceCheckUnderOwnerQuotaLock(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "cleanup-final-check-user", Role: "user"}}
	resource := createStaleResource(t, store, storagedto.Resource{
		ID: "res-final-check", UserID: users.actor.ID, Status: storagedto.ResourceStatusPending,
		Provider: "local", ObjectKey: "users/cleanup-final-check-user/image/final.png", Size: 4,
	})
	if err := PutLocalObject(resource.ObjectKey, []byte("data")); err != nil {
		t.Fatal(err)
	}
	precheckDone := make(chan struct{}, 1)
	refs := &hookReferences{}
	refs.onCall = func(call int) {
		if call == 1 {
			precheckDone <- struct{}{}
		}
	}
	svc := newCleanupTestService(t, store, users, refs)
	lockHeld := make(chan struct{})
	releaseLock := make(chan struct{})
	go func() {
		_ = svc.runtime().WithQuota(users.actor.ID, func() error {
			close(lockHeld)
			<-releaseLock
			return nil
		})
	}()
	<-lockHeld
	cleaned := make(chan struct{})
	go func() {
		svc.cleanupStaleUnreadyResourcesContext(context.Background(), 10)
		close(cleaned)
	}()
	select {
	case <-precheckDone:
	case <-time.After(3 * time.Second):
		t.Fatal("cleanup precheck did not run")
	}
	// 在最终引用检查/认领获取账号锁前新增素材引用：清理必须等待锁并在锁内重新检查，保留资源与对象。
	refs.setRefs(resource.ID, []storagedto.StorageObjectRef{{Kind: "素材", ID: "asset-raced"}})
	close(releaseLock)
	select {
	case <-cleaned:
	case <-time.After(3 * time.Second):
		t.Fatal("cleanup did not finish after quota lock released")
	}
	stored, err := storagerepository.NewStore(store).GetResource(resource.ID)
	if err != nil || stored.Status != storagedto.ResourceStatusPending {
		t.Fatalf("resource must be retained after concurrent reference addition: %#v err=%v", stored, err)
	}
	if _, statErr := os.Stat(mustLocalPath(t, resource.ObjectKey)); statErr != nil {
		t.Fatalf("referenced stale object must remain: %v", statErr)
	}
	var jobCount int64
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Where("resource_id = ?", resource.ID).Count(&jobCount).Error; err != nil || jobCount != 0 {
		t.Fatalf("retained resource must not enqueue deletion job: count=%d err=%v", jobCount, err)
	}
}

func TestRealUploadCompletionSerializesWithOwnerQuotaLock(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "cleanup-real-upload-user", Role: "user"}}
	atPersist := make(chan struct{}, 1)
	proceed := make(chan struct{})
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	svc := NewService(store, ServiceDeps{
		Settings:     &fakeSettingsGateway{},
		Users:        users,
		References:   fakeReferences{},
		OutboundPool: pool,
		ProbeStoredMedia: func(*storagedto.Resource, []byte, string) {
			select {
			case atPersist <- struct{}{}:
			default:
			}
			<-proceed
		},
		GoAsync: func(fn func(context.Context)) { fn(context.Background()) },
	})
	uploadDone := make(chan error, 1)
	go func() {
		_, err := svc.UploadUserResourceContext(context.Background(), users.actor.ID, "real.txt", "text/plain", []byte("real-upload-data"), "", 0, 0, 0)
		uploadDone <- err
	}()
	select {
	case <-atPersist:
	case <-time.After(3 * time.Second):
		t.Fatal("upload did not reach persist stage")
	}
	lockErr := svc.runtime().WithQuota(users.actor.ID, func() error {
		close(proceed)
		time.Sleep(80 * time.Millisecond)
		select {
		case err := <-uploadDone:
			return fmt.Errorf("upload completed while owner quota lock held: %v", err)
		default:
			return nil
		}
	})
	if lockErr != nil {
		t.Fatal(lockErr)
	}
	select {
	case err := <-uploadDone:
		if err != nil {
			t.Fatalf("upload completion after lock release failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("upload did not complete after quota lock released")
	}
	var resources []storagemodel.Resource
	if err := store.Where("user_id = ? AND status = ?", users.actor.ID, storagedto.ResourceStatusReady).Find(&resources).Error; err != nil || len(resources) != 1 {
		t.Fatalf("real upload should commit one ready resource: count=%d err=%v", len(resources), err)
	}
	svc.cleanupStaleUnreadyResourcesContext(context.Background(), 10)
	if _, err := storagerepository.NewStore(store).GetResource(resources[0].ID); err != nil {
		t.Fatalf("ready upload resource must survive stale cleanup: %v", err)
	}
	if _, statErr := os.Stat(mustLocalPath(t, resources[0].ObjectKey)); statErr != nil {
		t.Fatalf("ready upload object must remain: %v", statErr)
	}
}
