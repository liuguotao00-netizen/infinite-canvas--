package service

import (
	"bytes"
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"os"
	"sync"
	"testing"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/config"
	kernel "mfncanvas/internal/platform/kernel"
)

func TestUploadSessionCompletionFailureRetainsChunksForRetry(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "retry-user", Role: "user"}}
	app := localStorageService(t, store, users)
	ctx := context.Background()
	session, err := app.CreateUploadSession(ctx, CreateUploadSessionRequest{
		Size: 4, Filename: "retry.bin", ContentType: "application/octet-stream",
	})
	if err != nil {
		t.Fatalf("create upload session: %v", err)
	}
	// 缺片失败必须保留会话目录与 active 预留，允许继续补片后重试。
	if _, err := app.CompleteUploadSession(ctx, session.UploadID); err == nil {
		t.Fatal("complete without chunks must fail")
	}
	if _, statErr := os.Stat(ChunkUploadDir(session.UploadID)); statErr != nil {
		t.Fatalf("failed completion must keep chunk dir: %v", statErr)
	}
	reservation, err := storagerepository.NewStore(store).GetUploadReservation(session.UploadID)
	if err != nil || reservation == nil || reservation.Status != storagedto.UploadReservationStatusActive || reservation.ConsumedAt != "" {
		t.Fatalf("failed completion must keep active reservation: %#v err=%v", reservation, err)
	}
	if err := app.PutUploadChunk(ctx, session.UploadID, 0, bytes.NewReader([]byte("data")), 4); err != nil {
		t.Fatalf("put chunk after failed complete: %v", err)
	}
	result, err := app.CompleteUploadSession(ctx, session.UploadID)
	if err != nil {
		t.Fatalf("retry complete: %v", err)
	}
	if result.ID == "" || result.Bytes != 4 {
		t.Fatalf("completed = %#v", result)
	}
	if _, statErr := os.Stat(ChunkUploadDir(session.UploadID)); !os.IsNotExist(statErr) {
		t.Fatalf("successful completion must remove chunk dir: %v", statErr)
	}
	reservation, err = storagerepository.NewStore(store).GetUploadReservation(session.UploadID)
	if err != nil || reservation.Status != storagedto.UploadReservationStatusConsumed || reservation.ResourceID != result.ID {
		t.Fatalf("reservation after complete = %#v err=%v", reservation, err)
	}
}

func TestConcurrentUploadSessionsReserveQuotaWithoutOversell(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "quota-user", Role: "user"}}
	policy := DefaultRuntimePolicy()
	policy.Resource.ResourceUploadMB = 999
	policy.Resource.GeneratedFileMB = 999
	policy.Resource.DailyUploadMB = 100000
	policy.Resource.StoredFileGB = 1
	app := NewService(store, ServiceDeps{
		Settings: &fakeSettingsGateway{runtime: policy},
		Users:    users,
		GoAsync:  func(fn func(context.Context)) { fn(context.Background()) },
	})
	ctx := context.Background()
	size := int64(600) << 20
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			_, errs[index] = app.CreateUploadSession(ctx, CreateUploadSessionRequest{
				Size: size, Filename: "big.bin", ContentType: "application/octet-stream",
			})
		}(i)
	}
	close(start)
	wg.Wait()
	success, failed := 0, 0
	for _, err := range errs {
		if err == nil {
			success++
			continue
		}
		failed++
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonStorageCapacityExceeded {
			t.Fatalf("unexpected concurrent quota error: %v", err)
		}
	}
	if success != 1 || failed != 1 {
		t.Fatalf("concurrent quota reservations success=%d failed=%d errs=%v", success, failed, errs)
	}
	// 过期清理释放预留后可以重新创建。
	app.CleanupExpiredUploadSessionsContext(ctx, time.Now().UTC().Add(UploadReservationTTL+time.Minute))
	if _, err := app.CreateUploadSession(ctx, CreateUploadSessionRequest{
		Size: int64(700) << 20, Filename: "after-cleanup.bin", ContentType: "application/octet-stream",
	}); err != nil {
		t.Fatalf("reservation after cleanup should succeed: %v", err)
	}
}

func TestGeneratedResourceUsesActiveReservationQuota(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "gen-quota-user", Role: "user"}}
	policy := DefaultRuntimePolicy()
	policy.Resource.GeneratedFileMB = 999
	policy.Resource.DailyUploadMB = 100000
	policy.Resource.StoredFileGB = 1
	app := NewService(store, ServiceDeps{
		Settings: &fakeSettingsGateway{runtime: policy},
		Users:    users,
		GoAsync:  func(fn func(context.Context)) { fn(context.Background()) },
	})
	now := time.Now().UTC()
	held := &storagemodel.UploadReservation{
		ID: "held-reservation", UserID: "gen-quota-user", Size: 1 << 30, ReservedBytes: 1 << 30,
		Day: now.Format("2006-01-02"), Kind: storagedto.UploadReservationChunk,
		Status: storagedto.UploadReservationStatusActive, ExpiresAt: now.Add(time.Hour).Format(time.RFC3339), CreatedAt: now.Format(time.RFC3339),
	}
	if err := storagerepository.NewStore(store).CreateUploadReservation(held); err != nil {
		t.Fatal(err)
	}
	if _, err := app.StoreGeneratedResourceContext(context.Background(), "gen-quota-user", "image/png", []byte("png-bytes"), 0, 0, 0); err == nil {
		t.Fatal("generated result must not exceed quota while reservation active")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonStorageCapacityExceeded {
			t.Fatalf("generated quota error = %v", err)
		}
	}
	// 释放预留后生成结果可通过同一配额入口保存，且成功结算不残留 active 预留。
	if err := storagerepository.NewStore(store).ReleaseUploadReservation(held.ID); err != nil {
		t.Fatal(err)
	}
	stored, err := app.StoreGeneratedResourceContext(context.Background(), "gen-quota-user", "image/png", []byte("png-bytes"), 0, 0, 0)
	if err != nil || stored.ID == "" {
		t.Fatalf("generated result after release = %#v err=%v", stored, err)
	}
	var active int64
	if err := store.Model(&storagemodel.UploadReservation{}).Where("user_id = ? AND status = ?", "gen-quota-user", storagedto.UploadReservationStatusActive).Count(&active).Error; err != nil || active != 0 {
		t.Fatalf("active reservations = %d err=%v", active, err)
	}
}

func TestConcurrentSameUploadKeyIsIdempotentAndConsumesReservations(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "idem-user", Role: "user"}}
	app := localStorageService(t, store, users)
	ctx := context.Background()
	payload := []byte("same-content")
	start := make(chan struct{})
	var wg sync.WaitGroup
	ids := make([]string, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			stored, err := app.UploadUserResourceContext(ctx, "idem-user", "same.txt", "text/plain", payload, "idem-key-1", 0, 0, 0)
			ids[index], errs[index] = stored.ID, err
		}(i)
	}
	close(start)
	wg.Wait()
	for i := 0; i < 2; i++ {
		if errs[i] != nil {
			t.Fatalf("concurrent upload[%d] failed: %v", i, errs[i])
		}
	}
	if ids[0] == "" || ids[0] != ids[1] {
		t.Fatalf("concurrent same uploadKey ids = %v", ids)
	}
	var resourceCount int64
	if err := store.Model(&storagemodel.Resource{}).Where("user_id = ? AND status = ?", "idem-user", storagedto.ResourceStatusReady).Count(&resourceCount).Error; err != nil || resourceCount != 1 {
		t.Fatalf("resource count = %d err=%v", resourceCount, err)
	}
	var activeReservations int64
	if err := store.Model(&storagemodel.UploadReservation{}).Where("user_id = ? AND status = ?", "idem-user", storagedto.UploadReservationStatusActive).Count(&activeReservations).Error; err != nil || activeReservations != 0 {
		t.Fatalf("active reservations = %d err=%v", activeReservations, err)
	}
}

func TestMediaStagingFilesIncludedInCleanup(t *testing.T) {
	withTempDataDir(t)
	dir := config.DataPath("media-staging")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldPath := dir + "/result-old"
	freshPath := dir + "/result-fresh"
	for _, path := range []string{oldPath, freshPath} {
		if err := os.WriteFile(path, []byte("x"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Now().Add(-UploadTempRetention - time.Minute)
	if err := os.Chtimes(oldPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	CleanupStaleMediaStagingFiles(time.Now())
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("expired media staging file should be removed: %v", err)
	}
	if _, err := os.Stat(freshPath); err != nil {
		t.Fatalf("fresh media staging file should remain: %v", err)
	}
}
