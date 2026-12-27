package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mfncanvas/internal/testutil/testdb"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	storageMod "mfncanvas/internal/modules/storage"
	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
)

func setupTestMediaStreamDir(t *testing.T) string {
	t.Helper()
	prev := config.Cfg.DataDir
	tmpDir := t.TempDir()
	config.Cfg.DataDir = tmpDir
	t.Cleanup(func() { config.Cfg.DataDir = prev })
	return MediaStreamTempDir()
}

func assertMediaStreamDirEmpty(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatalf("read media stream dir: %v", err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("expected media stream dir to be clean, found leftovers: %v", names)
	}
}

func TestStreamToTempFileSuccessAndCleanup(t *testing.T) {
	dir := setupTestMediaStreamDir(t)
	payload := append([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, bytes.Repeat([]byte("A"), 2048)...)

	streamFile, err := StreamToTempFile(bytes.NewReader(payload), int64(len(payload)), "unit-video")
	if err != nil {
		t.Fatalf("StreamToTempFile failed: %v", err)
	}
	if streamFile.Size != int64(len(payload)) {
		t.Fatalf("size=%d want=%d", streamFile.Size, len(payload))
	}
	if len(streamFile.Head) != mediaStreamHeadProbeBytes {
		t.Fatalf("head len=%d want=%d", len(streamFile.Head), mediaStreamHeadProbeBytes)
	}
	if !bytes.Equal(streamFile.Head, payload[:mediaStreamHeadProbeBytes]) {
		t.Fatal("head probe bytes mismatch")
	}
	if !isPathWithinMediaStreamDir(streamFile.Path) {
		t.Fatalf("expected file path inside %q, got %q", dir, streamFile.Path)
	}
	got, err := io.ReadAll(streamFile.File)
	if err != nil {
		t.Fatalf("read back stream file: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("streamed file content mismatch")
	}
	streamFile.CloseAndRemove()
	streamFile.CloseAndRemove() // 幂等清理验证
	assertMediaStreamDirEmpty(t, dir)
}

func TestStreamToTempFileRejectsOversizeAndErrorsWithoutLeak(t *testing.T) {
	dir := setupTestMediaStreamDir(t)

	if _, err := StreamToTempFile(bytes.NewReader(make([]byte, 2049)), 2048, "oversize"); !errors.Is(err, ErrMediaStreamLimitExceeded) {
		t.Fatalf("expected ErrMediaStreamLimitExceeded, got %v", err)
	}
	assertMediaStreamDirEmpty(t, dir)

	if _, err := StreamToTempFile(bytes.NewReader(nil), 2048, "empty"); !errors.Is(err, ErrMediaStreamEmpty) {
		t.Fatalf("expected ErrMediaStreamEmpty, got %v", err)
	}
	assertMediaStreamDirEmpty(t, dir)

	readErr := errors.New("boom stream")
	if _, err := StreamToTempFile(errReader{err: readErr}, 2048, "readerr"); !errors.Is(err, readErr) {
		t.Fatalf("expected %v, got %v", readErr, err)
	}
	assertMediaStreamDirEmpty(t, dir)
}

type errReader struct{ err error }

func (r errReader) Read([]byte) (int, error) { return 0, r.err }

func TestStoreGeneratedResourceFromFileContext(t *testing.T) {
	dir := setupTestMediaStreamDir(t)
	db := testdb.OpenTestDB(t)
	app := NewService(db, ServiceDeps{
		Settings: testStorageSettingsGateway{},
		Runtime:  storageMod.NewRuntime(),
	})

	mp4 := append([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, bytes.Repeat([]byte{0x42}, 4096)...)
	streamFile, err := StreamToTempFile(bytes.NewReader(mp4), int64(len(mp4)), "gen-mp4")
	if err != nil {
		t.Fatal(err)
	}
	defer streamFile.CloseAndRemove()

	// 1. 显式调用 StoreGeneratedResourceFromFileContext 零整包流式入库。
	stored, err := app.StoreGeneratedResourceFromFileContext(context.Background(), "stream-user-1", "video/mp4", streamFile.Path, streamFile.Size, 1280, 720, 5000)
	if err != nil {
		t.Fatalf("StoreGeneratedResourceFromFileContext failed: %v", err)
	}
	if stored.Bytes != int64(len(mp4)) || stored.MimeType != "video/mp4" {
		t.Fatalf("unexpected stored resource: %+v", stored)
	}

	// 2. 大小不匹配或空路径必须拒绝。
	if _, err := app.StoreGeneratedResourceFromFileContext(context.Background(), "stream-user-1", "video/mp4", streamFile.Path, streamFile.Size+1, 0, 0, 0); err == nil {
		t.Fatal("expected size mismatch to be rejected")
	}
	if _, err := app.StoreGeneratedResourceFromFileContext(context.Background(), "stream-user-1", "video/mp4", "", 0, 0, 0, 0); err == nil {
		t.Fatal("expected empty file path to be rejected")
	}
	// 3. StoreGeneratedResourceContext 传入空字节直接返回错误，不再存在隐式 ctx 暗道。
	if _, err := app.StoreGeneratedResourceContext(context.Background(), "stream-user-1", "video/mp4", nil, 0, 0, 0); err == nil {
		t.Fatal("expected empty data to be rejected by StoreGeneratedResourceContext")
	}

	streamFile.CloseAndRemove()
	assertMediaStreamDirEmpty(t, dir)
}

func TestCleanupStaleMediaStreamFilesRemovesOnlyExpired(t *testing.T) {
	dir := setupTestMediaStreamDir(t)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	stalePath := filepath.Join(dir, "stale.tmp")
	freshPath := filepath.Join(dir, "fresh.tmp")
	if err := os.WriteFile(stalePath, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(freshPath, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := now.Add(-(UploadTempRetention + time.Minute))
	if err := os.Chtimes(stalePath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	CleanupStaleMediaStreamFiles(now)
	if _, err := os.Stat(stalePath); !os.IsNotExist(err) {
		t.Fatalf("expected stale media stream file removed, err=%v", err)
	}
	if _, err := os.Stat(freshPath); err != nil {
		t.Fatalf("expected fresh media stream file retained, err=%v", err)
	}
}

type testStorageSettingsGateway struct{}

func (testStorageSettingsGateway) LoadRuntimePolicy(*gorm.DB) (storagedto.RuntimePolicy, error) {
	return DefaultRuntimePolicy(), nil
}

func TestCleanupStorageCapacityAdvisoryLockSkipsWhenHeld(t *testing.T) {
	db := testdb.OpenTestDB(t)
	app := NewService(db, ServiceDeps{
		Settings: testStorageSettingsGateway{},
		Runtime:  storageMod.NewRuntime(),
	})

	acquired := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := database.TryWithAdvisoryLock(context.Background(), db, "storage-capacity", func(context.Context) error {
			close(acquired)
			<-release
			return nil
		})
		done <- err
	}()
	<-acquired

	started := time.Now()
	app.MeasureAllEnabledStorageProvidersContext(context.Background())
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("MeasureAllEnabledStorageProvidersContext should return immediately when lock held, took %s", elapsed)
	}

	close(release)
	if err := <-done; err != nil {
		t.Fatalf("lock holder err: %v", err)
	}
}
