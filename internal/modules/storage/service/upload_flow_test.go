package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
)

func TestUploadSessionStreamsCompleteAndCleansChunks(t *testing.T) {
	withTempDataDir(t)
	store := database.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "upload-stream-user", Role: "user"}}
	app := localStorageService(t, store, users)
	ctx := context.Background()
	firstChunk := bytes.Repeat([]byte("A"), int(UploadChunkSizeBytes))
	lastChunk := []byte("12345")
	totalSize := int64(len(firstChunk) + len(lastChunk))
	session, err := app.CreateUploadSession(ctx, CreateUploadSessionRequest{
		Size: totalSize, Filename: "report.pdf", ContentType: "application/pdf",
	})
	if err != nil {
		t.Fatalf("create upload session: %v", err)
	}
	if session.ChunkCount != 2 {
		t.Fatalf("chunk count = %d, want 2", session.ChunkCount)
	}
	if err := app.PutUploadChunk(ctx, session.UploadID, 0, bytes.NewReader(firstChunk), int64(len(firstChunk))); err != nil {
		t.Fatalf("put chunk 0: %v", err)
	}
	if err := app.PutUploadChunk(ctx, session.UploadID, 1, bytes.NewReader(lastChunk), int64(len(lastChunk))); err != nil {
		t.Fatalf("put chunk 1: %v", err)
	}
	result, err := app.CompleteUploadSession(WithIdempotencyKey(ctx, "upload-session-"+session.UploadID), session.UploadID)
	if err != nil {
		t.Fatalf("complete upload session: %v", err)
	}
	if result.ID == "" || result.Bytes != totalSize || result.MimeType != "application/pdf" {
		t.Fatalf("completed result = %#v", result)
	}
	if _, statErr := os.Stat(ChunkUploadDir(session.UploadID)); !os.IsNotExist(statErr) {
		t.Fatalf("chunk dir should be removed after complete, stat err=%v", statErr)
	}
	resource, err := storagerepository.NewStore(store).GetResource(result.ID)
	if err != nil {
		t.Fatalf("get resource: %v", err)
	}
	expectedHash := sha256.Sum256(append(append([]byte{}, firstChunk...), lastChunk...))
	if resource.ETag != hex.EncodeToString(expectedHash[:]) || resource.Size != totalSize {
		t.Fatalf("resource etag/size = %q/%d", resource.ETag, resource.Size)
	}
	stream, err := GetLocalObjectStream(resource.ObjectKey, "")
	if err != nil {
		t.Fatalf("open stored object: %v", err)
	}
	stored := new(bytes.Buffer)
	_, _ = stored.ReadFrom(stream.Body)
	_ = stream.Body.Close()
	if stored.Len() != int(totalSize) || !bytes.Equal(stored.Bytes()[len(firstChunk):], lastChunk) {
		t.Fatalf("stored object mismatch len=%d", stored.Len())
	}
}

func TestUploadSessionConcurrentCompleteOnlyOnce(t *testing.T) {
	withTempDataDir(t)
	store := database.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "upload-race-user", Role: "user"}}
	app := localStorageService(t, store, users)
	ctx := context.Background()
	payload := []byte("concurrent-complete")
	session, err := app.CreateUploadSession(ctx, CreateUploadSessionRequest{
		Size: int64(len(payload)), Filename: "payload.bin", ContentType: "application/octet-stream",
	})
	if err != nil {
		t.Fatalf("create upload session: %v", err)
	}
	if err := app.PutUploadChunk(ctx, session.UploadID, 0, bytes.NewReader(payload), int64(len(payload))); err != nil {
		t.Fatalf("put chunk: %v", err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]UploadedStorageObject, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			results[index], errs[index] = app.CompleteUploadSession(ctx, session.UploadID)
		}(i)
	}
	close(start)
	wg.Wait()
	// 并发 complete 必须幂等返回同一资源，而不是产生两个资源或一个报错。
	for i := 0; i < 2; i++ {
		if errs[i] != nil {
			t.Fatalf("concurrent complete[%d] returned error: %v (other err=%v)", i, errs[i], errs[1-i])
		}
		if results[i].ID == "" || results[i].ID != results[0].ID {
			t.Fatalf("concurrent complete returned different resources: %#v vs %#v", results[0], results[i])
		}
	}
	// 重复顺序 complete 同样返回同一资源。
	again, err := app.CompleteUploadSession(ctx, session.UploadID)
	if err != nil {
		t.Fatalf("repeat complete: %v", err)
	}
	if again.ID != results[0].ID {
		t.Fatalf("repeat complete returned %s, want %s", again.ID, results[0].ID)
	}
}

func TestUploadSessionRejectsWrongChunkSize(t *testing.T) {
	withTempDataDir(t)
	store := database.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "upload-size-user", Role: "user"}}
	app := localStorageService(t, store, users)
	ctx := context.Background()
	session, err := app.CreateUploadSession(ctx, CreateUploadSessionRequest{
		Size: 10, Filename: "a.bin", ContentType: "application/octet-stream",
	})
	if err != nil {
		t.Fatalf("create upload session: %v", err)
	}
	t.Cleanup(func() {
		_ = storagerepository.NewStore(store).DeleteUploadReservation(session.UploadID)
		_ = os.RemoveAll(ChunkUploadDir(session.UploadID))
	})
	if err := app.PutUploadChunk(ctx, session.UploadID, 0, strings.NewReader("short"), 5); err == nil {
		t.Fatal("PutUploadChunk() should reject chunk shorter than expected size")
	}
	if err := app.PutUploadChunk(ctx, session.UploadID, 0, strings.NewReader("0123456789X"), 11); err == nil {
		t.Fatal("PutUploadChunk() should reject oversized chunk")
	}
	if _, err := os.Stat(ChunkUploadDir(session.UploadID) + "/chunk-000000.bin"); !os.IsNotExist(err) {
		t.Fatalf("rejected chunks must not be published, stat err=%v", err)
	}
}

func TestCleanupExpiredUploadSessionsRemovesReservationAndDir(t *testing.T) {
	withTempDataDir(t)
	store := database.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "upload-cleanup-user", Role: "user"}}
	app := localStorageService(t, store, users)
	ctx := context.Background()
	session, err := app.CreateUploadSession(ctx, CreateUploadSessionRequest{
		Size: 4, Filename: "cleanup.bin", ContentType: "application/octet-stream",
	})
	if err != nil {
		t.Fatalf("create upload session: %v", err)
	}
	if err := app.PutUploadChunk(ctx, session.UploadID, 0, bytes.NewReader([]byte("data")), 4); err != nil {
		t.Fatalf("put chunk: %v", err)
	}
	CleanupExpiredUploadSessions(store, time.Now().UTC().Add(UploadReservationTTL+time.Minute))
	if _, err := storagerepository.NewStore(store).GetUploadReservation(session.UploadID); err == nil {
		t.Fatal("expired upload reservation should be deleted")
	}
	if _, statErr := os.Stat(ChunkUploadDir(session.UploadID)); !os.IsNotExist(statErr) {
		t.Fatalf("expired chunk dir should be removed, stat err=%v", statErr)
	}
}

func TestUploadStorageObjectFromReaderRejectsSizeMismatch(t *testing.T) {
	withTempDataDir(t)
	store := database.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "direct-upload-user", Role: "user"}}
	app := localStorageService(t, store, users)
	_, err := app.UploadStorageObjectFromReader(context.Background(), "a.txt", "text/plain", 10, strings.NewReader("short"), UploadMediaMeta{})
	if err == nil || !strings.Contains(err.Error(), "大小不匹配") {
		t.Fatalf("expected size mismatch error, got %v", err)
	}
	entries, readErr := os.ReadDir(config.DataPath("upload-tmp"))
	if readErr == nil {
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "direct-") {
				t.Fatalf("temporary upload file should be removed: %s", entry.Name())
			}
		}
	}
}

func TestCleanupStaleUploadTempFilesRemovesOnlyExpired(t *testing.T) {
	withTempDataDir(t)
	dir := config.DataPath("upload-tmp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldPath := dir + "/direct-old.part"
	freshPath := dir + "/direct-fresh.part"
	for _, path := range []string{oldPath, freshPath} {
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Now().Add(-UploadTempRetention - time.Minute)
	if err := os.Chtimes(oldPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	CleanupStaleUploadTempFiles(time.Now())
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("expired upload temp file should be removed, stat err=%v", err)
	}
	if _, err := os.Stat(freshPath); err != nil {
		t.Fatalf("fresh upload temp file should remain: %v", err)
	}
}

func TestStoreGeneratedResourceFallsBackToLocalWithoutProviders(t *testing.T) {
	withTempDataDir(t)
	store := database.OpenTestDB(t)
	users := &fakeStorageUsers{actor: Actor{ID: "generated-user", Role: "user"}}
	app := localStorageService(t, store, users)
	stored, err := app.StoreGeneratedResourceContext(context.Background(), "generated-user", "image/png", []byte("png-bytes"), 0, 0, 0)
	if err != nil {
		t.Fatalf("store generated: %v", err)
	}
	if stored.ID == "" || stored.StorageKey != "resource:"+stored.ID {
		t.Fatalf("stored = %#v", stored)
	}
	var resource struct {
		Provider  string
		ObjectKey string
	}
	if err := store.Table("resources").Select("provider, object_key").Where("id = ?", stored.ID).Scan(&resource).Error; err != nil {
		t.Fatal(err)
	}
	if resource.Provider != "local" || resource.ObjectKey == "" {
		t.Fatalf("resource = %#v", resource)
	}
}
