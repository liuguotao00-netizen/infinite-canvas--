package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	storageMod "mfncanvas/internal/modules/storage"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/outbound"
)

func seedCloudStorageSetting(t *testing.T, store *gorm.DB, endpoint string, offloadEnabled bool) {
	t.Helper()
	setting := NormalizePrivateStorageSetting(storagedto.PrivateStorageSetting{
		OffloadEnabled: &offloadEnabled,
		Providers: []storagedto.StorageProvider{
			{
				ID:              "s3-primary",
				Name:            "Primary S3",
				Vendor:          storagedto.StorageVendorS3,
				Type:            storagedto.StorageProviderTypeS3,
				Endpoint:        endpoint,
				Region:          "us-east-1",
				Bucket:          "media",
				PathStyle:       true,
				S3Preset:        "custom",
				AccessKeyID:     "AKID",
				SecretAccessKey: "SECRET",
				Enabled:         true,
			},
		},
	})
	for i := range setting.Providers {
		encrypted, err := EncryptStorageProviderSecrets(setting.Providers[i])
		if err != nil {
			t.Fatalf("encrypt provider secrets: %v", err)
		}
		setting.Providers[i] = encrypted
	}
	raw, err := json.Marshal(setting)
	if err != nil {
		t.Fatalf("marshal storage setting: %v", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	record := storagemodel.StorageSetting{
		ID:        "platform",
		ValueJSON: string(raw),
		UpdatedAt: now,
	}
	if err := store.Save(&record).Error; err != nil {
		t.Fatalf("save storage setting: %v", err)
	}
	if err := SyncPlatformStorageLocationsTx(store, NormalizePrivateStorageSetting(storagedto.PrivateStorageSetting{
		OffloadEnabled: &offloadEnabled,
		Providers: []storagedto.StorageProvider{
			{
				ID: "s3-primary", Name: "Primary S3", Vendor: storagedto.StorageVendorS3,
				Type: storagedto.StorageProviderTypeS3, Endpoint: endpoint, Region: "us-east-1",
				Bucket: "media", PathStyle: true, S3Preset: "custom",
				AccessKeyID: "AKID", SecretAccessKey: "SECRET", Enabled: true,
			},
		},
	})); err != nil {
		t.Fatalf("sync storage location: %v", err)
	}
}

func TestPrimaryCloudWriteSharesStorageBreakerAndDegrades(t *testing.T) {
	withTempDataDir(t)
	withTestEncryptionKey(t)
	prevHosts := config.Cfg.AllowedPrivateUpstreamHosts
	prevInst := config.Cfg.AgentInstanceID
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	config.Cfg.AgentInstanceID = "node-breaker-1"
	t.Cleanup(func() {
		config.Cfg.AllowedPrivateUpstreamHosts = prevHosts
		config.Cfg.AgentInstanceID = prevInst
	})

	store := testdb.OpenTestDB(t)
	var putHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			putHits.Add(1)
		}
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)

	// 阶段 1：关闭本地补传，连续 3 次云端 500 触发熔断器打开，第 4 次请求必须零出站立即返回 ErrStorageCircuitOpen。
	seedCloudStorageSetting(t, store, server.URL, false)
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	rt := storageMod.NewRuntime()
	users := &fakeStorageUsers{actor: Actor{ID: "breaker-user", Role: "user"}}
	svc := NewService(store, ServiceDeps{
		Settings:     &fakeSettingsGateway{},
		Users:        users,
		Runtime:      rt,
		OutboundPool: pool,
		GoAsync:      func(fn func(context.Context)) { fn(context.Background()) },
	})
	for i := 0; i < 3; i++ {
		if _, err := svc.StoreGeneratedResourceContext(context.Background(), "breaker-user", "text/plain", []byte("fail"), 0, 0, 0); err == nil {
			t.Fatalf("attempt %d should fail on S3 500", i)
		}
	}
	hitsBeforeOpen := putHits.Load()
	if hitsBeforeOpen == 0 {
		t.Fatal("expected S3 PUT attempts before circuit opened")
	}
	_, err := svc.StoreGeneratedResourceContext(context.Background(), "breaker-user", "text/plain", []byte("blocked"), 0, 0, 0)
	if !errors.Is(err, ErrStorageCircuitOpen) {
		t.Fatalf("expected ErrStorageCircuitOpen after threshold failures, got %v", err)
	}
	if putHits.Load() != hitsBeforeOpen {
		t.Fatalf("open circuit must not send HTTP requests: before=%d after=%d", hitsBeforeOpen, putHits.Load())
	}

	// 阶段 2：开启本地补传，熔断开启时主写入直接零出站快速降级到本地并写入带 origin_instance_id 的 offload 任务；
	// 补传 worker 共享同一熔断器，同样零出站识别 circuit_open 延期重试。
	seedCloudStorageSetting(t, store, server.URL, true)
	stored, err := svc.StoreGeneratedResourceContext(context.Background(), "breaker-user", "text/plain", []byte("degraded-ok"), 0, 0, 0)
	if err != nil {
		t.Fatalf("degraded store with open circuit failed: %v", err)
	}
	if putHits.Load() != hitsBeforeOpen {
		t.Fatalf("degraded write with open circuit must not hit S3: before=%d after=%d", hitsBeforeOpen, putHits.Load())
	}
	var job storagemodel.ResourceOffloadJob
	if err := store.Where("resource_id = ?", stored.ID).First(&job).Error; err != nil {
		t.Fatalf("offload job should be enqueued: %v", err)
	}
	if job.OriginInstanceID != "node-breaker-1" {
		t.Fatalf("offload job origin_instance_id = %q, want node-breaker-1", job.OriginInstanceID)
	}
	if err := svc.processOneResourceOffloadJobContext(context.Background(), "offload-breaker-worker"); err != nil {
		t.Fatalf("process offload during open circuit: %v", err)
	}
	if putHits.Load() != hitsBeforeOpen {
		t.Fatalf("offload worker must share storageBreaker and avoid S3 hits: before=%d after=%d", hitsBeforeOpen, putHits.Load())
	}
	if err := store.Where("id = ?", job.ID).First(&job).Error; err != nil {
		t.Fatalf("reload offload job: %v", err)
	}
	if job.LastErrorCode != "circuit_open" || job.Status != storagedto.ResourceOffloadPending {
		t.Fatalf("expected circuit_open retry state, got status=%s code=%s", job.Status, job.LastErrorCode)
	}
}

type structuredRefLookup struct{}

func (structuredRefLookup) ListReferences(tx *gorm.DB, resourceID string) ([]storagedto.StorageObjectRef, error) {
	refs, err := ListStructuredStorageReferencesBatch(tx, []string{resourceID})
	if err != nil {
		return nil, err
	}
	return refs[resourceID], nil
}

func (structuredRefLookup) ListReferencesBatch(tx *gorm.DB, resourceIDs []string) (map[string][]storagedto.StorageObjectRef, error) {
	return ListStructuredStorageReferencesBatch(tx, resourceIDs)
}

func TestDeleteStorageObjectPreventsTOCTOUAndInvalidatesCache(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	mr := miniredis.RunT(t)
	clientA := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	clientB := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() {
		_ = clientA.Close()
		_ = clientB.Close()
	})

	rtA := storageMod.NewRuntime()
	rtB := storageMod.NewRuntime()
	rtA.SetRedisClient(clientA)
	rtB.SetRedisClient(clientB)
	listenCtx, cancelListen := context.WithCancel(context.Background())
	listenDone := make(chan error, 1)
	go func() { listenDone <- rtB.RunCacheInvalidationListener(listenCtx) }()
	t.Cleanup(func() {
		cancelListen()
		<-listenDone
	})
	channel := storageMod.StorageCacheInvalidationChannel()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if mr.PubSubNumSub(channel)[channel] >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	users := &fakeStorageUsers{actor: Actor{ID: "toctou-user", Role: "user"}}
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	svc := NewService(store, ServiceDeps{
		Settings:     &fakeSettingsGateway{},
		Users:        users,
		References:   structuredRefLookup{},
		Runtime:      rtA,
		OutboundPool: pool,
		GoAsync:      func(fn func(context.Context)) { fn(context.Background()) },
	})

	stored, err := svc.UploadStorageObjectWithProvider(context.Background(), "doc.txt", "text/plain", []byte("toctou-payload"))
	if err != nil {
		t.Fatalf("upload: %v", err)
	}

	// 模拟并发 TOCTOU：另一事务先锁住资源行并写入新的 resource_references，DeleteStorageObject 必须等待行锁并在同一事务内观察到新引用而阻断删除。
	tx := store.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	if _, err := storagerepository.NewStore(tx).GetResourceForUpdateTx(tx, stored.ID); err != nil {
		_ = tx.Rollback()
		t.Fatalf("lock resource in competing tx: %v", err)
	}

	delErrCh := make(chan error, 1)
	go func() {
		delErrCh <- svc.DeleteStorageObject(context.Background(), stored.ID)
	}()
	time.Sleep(80 * time.Millisecond)
	if err := storagerepository.NewStore(tx).ReplaceResourceReferencesTx(
		context.Background(), tx, storagedto.ResourceReferenceOwnerAsset, "asset-toctou-1", "toctou-user", []string{stored.ID}, time.Now().UTC(),
	); err != nil {
		_ = tx.Rollback()
		t.Fatalf("insert concurrent reference: %v", err)
	}
	if err := tx.Commit().Error; err != nil {
		t.Fatalf("commit competing tx: %v", err)
	}
	select {
	case err := <-delErrCh:
		if err == nil || !strings.Contains(err.Error(), "仍被引用") {
			t.Fatalf("expected deletion blocked by concurrent reference, got err=%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("DeleteStorageObject did not finish after competing tx committed")
	}
	resAfterBlocked, err := storagerepository.NewStore(store).GetResource(stored.ID)
	if err != nil || resAfterBlocked.Status != storagedto.ResourceStatusReady {
		t.Fatalf("blocked resource must stay ready: %#v err=%v", resAfterBlocked, err)
	}

	// 移除引用后删除成功，同时失效本机与跨实例（rtB）缓存。
	if err := storagerepository.NewStore(store).DeleteResourceReferencesByOwnerTx(
		context.Background(), store, storagedto.ResourceReferenceOwnerAsset, "asset-toctou-1",
	); err != nil {
		t.Fatalf("remove ref: %v", err)
	}
	_, epochA, _ := rtA.Lookup("toctou-user")
	rtA.Store("toctou-user", storageMod.AccountFileStorageUsage{UsedBytes: 14}, epochA)
	_, epochB, _ := rtB.Lookup("toctou-user")
	rtB.Store("toctou-user", storageMod.AccountFileStorageUsage{UsedBytes: 14}, epochB)

	if err := svc.DeleteStorageObject(context.Background(), stored.ID); err != nil {
		t.Fatalf("delete unreferenced resource: %v", err)
	}
	if _, _, ok := rtA.Lookup("toctou-user"); ok {
		t.Fatal("local usage cache must be invalidated after DeleteStorageObject")
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, _, ok := rtB.Lookup("toctou-user"); !ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, _, ok := rtB.Lookup("toctou-user"); ok {
		t.Fatal("remote instance usage cache must be invalidated via Redis after DeleteStorageObject")
	}
}

func TestAdminDeleteStorageObjectsPreventsTOCTOUAndInvalidatesCache(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	rt := storageMod.NewRuntime()
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)

	users := &fakeStorageUsers{actor: Actor{ID: "admin-del-u1", Role: "user"}}
	svc := NewService(store, ServiceDeps{
		Settings:     &fakeSettingsGateway{},
		Users:        users,
		References:   structuredRefLookup{},
		Runtime:      rt,
		OutboundPool: pool,
		GoAsync:      func(fn func(context.Context)) { fn(context.Background()) },
	})
	res1, err := svc.UploadStorageObjectWithProvider(context.Background(), "one.txt", "text/plain", []byte("one"))
	if err != nil {
		t.Fatal(err)
	}
	res2, err := svc.UploadStorageObjectWithProvider(context.Background(), "two.txt", "text/plain", []byte("two"))
	if err != nil {
		t.Fatal(err)
	}

	// 并发锁住 res1 并添加引用，res2 保持零引用。
	tx := store.Begin()
	if _, err := storagerepository.NewStore(tx).GetResourceForUpdateTx(tx, res1.ID); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	_, epoch, _ := rt.Lookup("admin-del-u1")
	rt.Store("admin-del-u1", storageMod.AccountFileStorageUsage{UsedBytes: 6}, epoch)

	type adminRes struct {
		out AdminDeleteStorageResult
		err error
	}
	ch := make(chan adminRes, 1)
	go func() {
		out, delErr := svc.AdminDeleteStorageObjects([]string{res1.ID, res2.ID})
		ch <- adminRes{out: out, err: delErr}
	}()
	time.Sleep(80 * time.Millisecond)
	if err := storagerepository.NewStore(tx).ReplaceResourceReferencesTx(
		context.Background(), tx, storagedto.ResourceReferenceOwnerAsset, "asset-admin-1", "admin-del-u1", []string{res1.ID}, time.Now().UTC(),
	); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit().Error; err != nil {
		t.Fatal(err)
	}
	got := <-ch
	if got.err != nil {
		t.Fatalf("AdminDeleteStorageObjects error: %v", got.err)
	}
	if len(got.out.Deleted) != 1 || got.out.Deleted[0] != res2.ID || len(got.out.Blocked) != 1 || got.out.Blocked[0].ID != res1.ID {
		t.Fatalf("unexpected admin delete result: %+v", got.out)
	}
	if _, _, ok := rt.Lookup("admin-del-u1"); ok {
		t.Fatal("user cache must be invalidated after AdminDeleteStorageObjects")
	}
}
