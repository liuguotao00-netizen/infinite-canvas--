package service

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"os"
	"path/filepath"
	"testing"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
)

func TestDeleteStorageObjectIgnoresCanceledRequestContext(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "cancel-user", Role: "user"}}
	svc := localStorageService(t, store, users)
	stored, err := svc.UploadStorageObjectWithProvider(context.Background(), "a.txt", "text/plain", []byte("cancel-cleanup"))
	if err != nil {
		t.Fatal(err)
	}
	resource, err := storagerepository.NewStore(store).GetResource(stored.ID)
	if err != nil {
		t.Fatal(err)
	}
	localPath, err := LocalObjectPath(resource.ObjectKey)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := svc.DeleteStorageObject(ctx, stored.ID); err != nil {
		t.Fatalf("delete with canceled request ctx: %v", err)
	}
	if _, err := os.Stat(localPath); !os.IsNotExist(err) {
		t.Fatalf("object should be cleaned with independent bounded ctx, stat err=%v", err)
	}
}

func TestResourceDeletionFailureStaysInOutboxAndRetries(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "outbox-user", Role: "user"}}
	svc := localStorageService(t, store, users)
	now := time.Now().UTC()
	job := storagemodel.ResourceDeletionJob{
		ID: "rdel-retry", UserID: "outbox-user", ResourceID: "res-retry", Provider: "s3",
		Endpoint: "https://s3.us-east-1.amazonaws.com", Bucket: "media", ObjectKey: "",
		Status: storagedto.ResourceDeletionStatusPending, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	svc.drainResourceDeletionJobsContext(context.Background(), 10)
	var retried storagemodel.ResourceDeletionJob
	if err := store.Where("id = ?", job.ID).First(&retried).Error; err != nil {
		t.Fatalf("failed deletion job must stay in outbox: %v", err)
	}
	if retried.Attempts < 1 || retried.Status != storagedto.ResourceDeletionStatusPending || retried.LastError == "" || !retried.NextAttemptAt.After(now) {
		t.Fatalf("retry job state = %#v", retried)
	}
	// 修复任务对象后再次排空应成功清理并移除 outbox 行。
	playbackKey := "retry-playback.mp4"
	path, err := PlaybackFilePath(playbackKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("playback"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Where("id = ?", job.ID).Updates(map[string]any{
		"endpoint": storagerepository.LocalPlaybackEndpointSentinel(), "object_key": playbackKey,
		"next_attempt_at": time.Now().UTC().Add(-time.Minute), "last_error": "",
	}).Error; err != nil {
		t.Fatal(err)
	}
	svc.drainResourceDeletionJobsContext(context.Background(), 10)
	var remaining int64
	if err := store.Model(&storagemodel.ResourceDeletionJob{}).Where("id = ?", job.ID).Count(&remaining).Error; err != nil || remaining != 0 {
		t.Fatalf("completed job should be deleted, remaining=%d err=%v", remaining, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("playback file should be cleaned after retry, stat err=%v", err)
	}
}
