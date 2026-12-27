package service

import (
	"context"
	"io"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/config"
)

func setupOffloadTestCloud(t *testing.T, store *gorm.DB, handler http.Handler) (string, string) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	provider := storagedto.StorageProvider{
		Type: storagedto.StorageProviderTypeS3, Vendor: storagedto.StorageVendorS3, Name: "offload-s3",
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
	return server.URL, location.ID
}

func createOffloadSourceResource(t *testing.T, store *gorm.DB, userID, resourceID, localKey string) storagedto.Resource {
	t.Helper()
	if err := PutLocalObject(localKey, []byte("data")); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	resource := storagedto.Resource{
		ID: resourceID, UserID: userID, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: localKey, MimeType: "image/png", Size: 4, CreatedAt: now, UpdatedAt: now,
	}
	if err := storagerepository.NewStore(store).CreateResource(&resource); err != nil {
		t.Fatal(err)
	}
	return resource
}

func TestOffloadCASFailureDoesNotDeleteAdoptedCloudObject(t *testing.T) {
	withTempDataDir(t)
	withTestEncryptionKey(t)
	previousHosts := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = previousHosts })
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "offload-adopt-user", Role: "user"}}
	putStarted := make(chan struct{}, 1)
	releasePut := make(chan struct{})
	var deleteCount atomic.Int32
	var deletedPath atomic.Value
	endpoint, locationID := setupOffloadTestCloud(t, store, http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.Method {
		case http.MethodPut:
			_, _ = io.Copy(io.Discard, request.Body)
			select {
			case putStarted <- struct{}{}:
			default:
			}
			<-releasePut
			writer.Header().Set("ETag", `"etag-1"`)
			writer.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			deleteCount.Add(1)
			deletedPath.Store(request.URL.Path)
			writer.WriteHeader(http.StatusNoContent)
		default:
			writer.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	resource := createOffloadSourceResource(t, store, users.actor.ID, "res-offload-adopt", "users/offload-adopt-user/image/local.png")
	const targetKey = "tenant/offload-adopted.png"
	now := time.Now().UTC()
	job := &storagemodel.ResourceOffloadJob{
		ID: "offload-adopt", UserID: users.actor.ID, ResourceID: resource.ID,
		LocalObjectKey: resource.ObjectKey, Size: 4,
		TargetProvider: "s3", TargetEndpoint: endpoint, TargetBucket: "media",
		TargetStorageSettingID: locationID, TargetObjectKey: targetKey,
		Status: storagedto.ResourceOffloadPending, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(job).Error; err != nil {
		t.Fatal(err)
	}
	svc := newCleanupTestService(t, store, users, fakeReferences{})
	done := make(chan error, 1)
	go func() {
		done <- svc.processOneResourceOffloadJobContext(context.Background(), "offload-worker-adopt")
	}()
	select {
	case <-putStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("offload upload did not start")
	}
	// 补传上传在途时，另一条路径已采用同一云端对象，CAS 切换本地资源会失败。
	if err := store.Model(&storagemodel.Resource{}).Where("id = ?", resource.ID).Updates(map[string]any{
		"provider": "s3", "endpoint": endpoint, "bucket": "media", "storage_setting_id": locationID,
		"object_key": targetKey, "updated_at": time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	close(releasePut)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("offload process: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("offload process did not finish")
	}
	adopted, err := storagerepository.NewStore(store).GetResource(resource.ID)
	if err != nil || adopted.Provider != "s3" || adopted.ObjectKey != targetKey {
		t.Fatalf("adopted cloud resource changed: %#v err=%v", adopted, err)
	}
	var jobCount int64
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Count(&jobCount).Error; err != nil || jobCount != 0 {
		t.Fatalf("adopted cloud object must not enqueue deletion job: count=%d err=%v", jobCount, err)
	}
	svc.drainResourceDeletionJobsContext(context.Background(), 10)
	if deleteCount.Load() != 0 {
		t.Fatalf("adopted cloud object must not be deleted, delete attempts=%d path=%v", deleteCount.Load(), deletedPath.Load())
	}
	var updatedJob storagemodel.ResourceOffloadJob
	if err := store.Where("id = ?", job.ID).First(&updatedJob).Error; err != nil || updatedJob.Status != storagedto.ResourceOffloadCancelled {
		t.Fatalf("offload job status = %#v err=%v", updatedJob, err)
	}
}

func TestOffloadCASFailureEnqueuesOrphanCloudDeletion(t *testing.T) {
	withTempDataDir(t)
	withTestEncryptionKey(t)
	previousHosts := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = previousHosts })
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "offload-orphan-user", Role: "user"}}
	putStarted := make(chan struct{}, 1)
	releasePut := make(chan struct{})
	var deleteCount atomic.Int32
	var deletedPath atomic.Value
	endpoint, locationID := setupOffloadTestCloud(t, store, http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.Method {
		case http.MethodPut:
			_, _ = io.Copy(io.Discard, request.Body)
			select {
			case putStarted <- struct{}{}:
			default:
			}
			<-releasePut
			writer.Header().Set("ETag", `"etag-1"`)
			writer.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			deleteCount.Add(1)
			deletedPath.Store(request.URL.Path)
			writer.WriteHeader(http.StatusNoContent)
		default:
			writer.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	resource := createOffloadSourceResource(t, store, users.actor.ID, "res-offload-orphan", "users/offload-orphan-user/image/local.png")
	const targetKey = "tenant/offload-orphan.png"
	now := time.Now().UTC()
	job := &storagemodel.ResourceOffloadJob{
		ID: "offload-orphan", UserID: users.actor.ID, ResourceID: resource.ID,
		LocalObjectKey: resource.ObjectKey, Size: 4,
		TargetProvider: "s3", TargetEndpoint: endpoint, TargetBucket: "media",
		TargetStorageSettingID: locationID, TargetObjectKey: targetKey,
		Status: storagedto.ResourceOffloadPending, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(job).Error; err != nil {
		t.Fatal(err)
	}
	svc := newCleanupTestService(t, store, users, fakeReferences{})
	done := make(chan error, 1)
	go func() {
		done <- svc.processOneResourceOffloadJobContext(context.Background(), "offload-worker-orphan")
	}()
	select {
	case <-putStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("offload upload did not start")
	}
	// 补传期间资源已切到另一个云端对象，刚上传的目标对象不再被采用。
	if err := store.Model(&storagemodel.Resource{}).Where("id = ?", resource.ID).Updates(map[string]any{
		"provider": "s3", "endpoint": endpoint, "bucket": "media", "storage_setting_id": locationID,
		"object_key": "tenant/other-object.png", "updated_at": time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	close(releasePut)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("offload process: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("offload process did not finish")
	}
	var jobs []storagemodel.ResourceDeletionJob
	if err := store.Where("object_key = ?", targetKey).Find(&jobs).Error; err != nil || len(jobs) != 1 {
		t.Fatalf("orphan cloud object should have retryable deletion job: %#v err=%v", jobs, err)
	}
	if jobs[0].ResourceID != "" || jobs[0].StorageSettingID != locationID || jobs[0].Endpoint != endpoint || jobs[0].Bucket != "media" {
		t.Fatalf("orphan deletion job fields = %#v", jobs[0])
	}
	svc.drainResourceDeletionJobsContext(context.Background(), 10)
	if deleteCount.Load() != 1 {
		t.Fatalf("orphan cloud delete attempts = %d, want 1", deleteCount.Load())
	}
	if path, _ := deletedPath.Load().(string); !strings.Contains(path, "offload-orphan.png") {
		t.Fatalf("orphan delete path = %q", path)
	}
	var remaining int64
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Where("object_key = ?", targetKey).Count(&remaining).Error; err != nil || remaining != 0 {
		t.Fatalf("orphan deletion job should complete, remaining=%d err=%v", remaining, err)
	}
}
