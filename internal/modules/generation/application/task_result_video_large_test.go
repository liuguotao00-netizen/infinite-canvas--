package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"gorm.io/gorm"

	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func useIsolatedMediaStreamDir(t *testing.T) string {
	t.Helper()
	prev := config.Cfg.DataDir
	config.Cfg.DataDir = t.TempDir()
	t.Cleanup(func() { config.Cfg.DataDir = prev })
	return storagesvc.MediaStreamTempDir()
}

func assertStreamTempClean(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatalf("read media stream dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected zero leftover temp files in %s, found %d", dir, len(entries))
	}
}

func TestDeclarativeMediaPersistsLargeVideoDirectly(t *testing.T) {
	setTestPrivateUpstreams(t)
	streamDir := useIsolatedMediaStreamDir(t)
	videoSize := int64(generationsvc.MaxProtocolResponseBytes + 1024)
	wantHash := sha256.New()
	chunk := bytes.Repeat([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0x11, 0x22, 0x33, 0x44}, 1024)
	for rem := videoSize; rem > 0; {
		n := min(int64(len(chunk)), rem)
		_, _ = wantHash.Write(chunk[:n])
		rem -= n
	}
	wantDigest := hex.EncodeToString(wantHash.Sum(nil))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		for rem := videoSize; rem > 0; {
			n := min(int64(len(chunk)), rem)
			_, _ = w.Write(chunk[:n])
			rem -= n
		}
	}))
	defer server.Close()

	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	var storedBytes int64
	var gotDigest string
	var sawFileDirect bool
	svc := New(nil, Deps{
		Storage: StorageDeps{
			GeneratedFileByteLimit: func(*gorm.DB) (int64, error) { return int64(256 << 20), nil },
			StoreGeneratedResourceFile: func(_ context.Context, _ *gorm.DB, userID, mime, filePath string, size int64, _, _ int, _ int64) (generationdto.StoredResource, error) {
				sawFileDirect = true
				f, err := os.Open(filePath)
				if err != nil {
					t.Fatalf("open streamed temp file: %v", err)
				}
				defer f.Close()
				h := sha256.New()
				n, err := io.Copy(h, f)
				if err != nil {
					t.Fatalf("hash streamed temp file: %v", err)
				}
				storedBytes = n
				gotDigest = hex.EncodeToString(h.Sum(nil))
				if n != size {
					t.Fatalf("streamed file size=%d want=%d", n, size)
				}
				return generationdto.StoredResource{
					ID: "res-video", URL: "/api/resources/res-video/file", StorageKey: "resource:res-video",
					Bytes: n, MimeType: mime,
				}, nil
			},
			StoreGeneratedResource: func(context.Context, *gorm.DB, string, string, []byte, int, int, int64) (generationdto.StoredResource, error) {
				t.Fatal("large video must use explicit StoreGeneratedResourceFile instead of StoreGeneratedResource")
				return generationdto.StoredResource{}, nil
			},
		},
		Runtime: RuntimeDeps{Pool: pool},
	})
	task := &generationdto.Task{ID: "task-video", UserID: "user-1"}
	ctx := context.WithValue(context.Background(), generationsvc.MediaExecutionTaskKey{}, generationsvc.MediaExecution{Task: task})

	item, err := svc.declarativeMediaItem(nil, ctx, generationsvc.ProtocolTransportConfig{BaseURL: server.URL}, protocol.MediaReference{URL: server.URL + "/video.mp4", MIMEType: "video/mp4"})
	if err != nil {
		t.Fatalf("declarativeMediaItem: %v", err)
	}
	if !sawFileDirect {
		t.Fatal("expected explicit StoreGeneratedResourceFile to be called")
	}
	if storedBytes != videoSize || gotDigest != wantDigest {
		t.Fatalf("stored bytes=%d (want %d) digest=%s (want %s)", storedBytes, videoSize, gotDigest, wantDigest)
	}
	assertStreamTempClean(t, streamDir)

	if _, hasDataURL := item["dataUrl"]; hasDataURL {
		t.Fatalf("large video must not keep dataUrl inline: %v", item)
	}
	if item["url"] != "/api/resources/res-video/file" || item["storageKey"] != "resource:res-video" {
		t.Fatalf("item = %v", item)
	}

	out := generationsvc.WrapDeclarativeMediaOutput("video", map[string]any{"mode": "video", "images": []any{item}})
	url, err := VideoURLFromDeclarativeResult(out)
	if err != nil || url != "/api/resources/res-video/file" {
		t.Fatalf("VideoURLFromDeclarativeResult url=%q err=%v", url, err)
	}
	result, err := declarativeTaskResult("video", out)
	if err != nil {
		t.Fatalf("declarativeTaskResult: %v", err)
	}
	result["url"] = url
	cleaned, err := taskResultReferencesOnly(context.Background(), task, result, func(context.Context, *generationdto.Task, string, []byte, generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
		t.Fatal("already stored media must not be persisted twice")
		return generationsvc.StoredResultRef{}, nil
	})
	if err != nil {
		t.Fatalf("taskResultReferencesOnly: %v", err)
	}
	if _, hasDataURL := cleaned["dataUrl"]; hasDataURL {
		t.Fatalf("cleaned result has dataUrl: %v", cleaned)
	}
	media, _ := cleaned["media"].([]any)
	if len(media) != 1 {
		t.Fatalf("cleaned media = %v", cleaned["media"])
	}
	itemMap, _ := media[0].(map[string]any)
	if itemMap["url"] != "/api/resources/res-video/file" {
		t.Fatalf("cleaned media item = %v", itemMap)
	}
}

func TestDeclarativeMediaRejectsFileOverGeneratedLimit(t *testing.T) {
	setTestPrivateUpstreams(t)
	streamDir := useIsolatedMediaStreamDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = io.Copy(w, io.LimitReader(infiniteReader{}, 4096))
	}))
	defer server.Close()
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	svc := New(nil, Deps{
		Storage: StorageDeps{
			GeneratedFileByteLimit: func(*gorm.DB) (int64, error) { return 1024, nil },
			StoreGeneratedResourceFile: func(context.Context, *gorm.DB, string, string, string, int64, int, int, int64) (generationdto.StoredResource, error) {
				t.Fatal("oversized media must not be stored")
				return generationdto.StoredResource{}, nil
			},
		},
		Runtime: RuntimeDeps{Pool: pool},
	})
	task := &generationdto.Task{ID: "task-video", UserID: "user-1"}
	ctx := context.WithValue(context.Background(), generationsvc.MediaExecutionTaskKey{}, generationsvc.MediaExecution{Task: task})
	if _, err := svc.declarativeMediaItem(nil, ctx, generationsvc.ProtocolTransportConfig{}, protocol.MediaReference{URL: server.URL + "/video.mp4", MIMEType: "video/mp4"}); err == nil {
		t.Fatal("expected oversized media error")
	}
	assertStreamTempClean(t, streamDir)
}

func TestStreamProtocolResultEndpointPersistsLargeVideoWithoutBase64(t *testing.T) {
	setTestPrivateUpstreams(t)
	streamDir := useIsolatedMediaStreamDir(t)
	videoSize := int64(generationsvc.MaxProtocolResponseBytes + 4096)
	chunk := bytes.Repeat([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0xaa, 0xbb, 0xcc, 0xdd}, 1024)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/gen":
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "job-large", "status": "succeeded"})
		case "/v1/jobs/job-large/content":
			w.Header().Set("Content-Type", "video/mp4")
			for rem := videoSize; rem > 0; {
				n := min(int64(len(chunk)), rem)
				_, _ = w.Write(chunk[:n])
				rem -= n
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter, err := protocol.LoadManifest([]byte(resultEndpointManifest("video", true)))
	if err != nil {
		t.Fatal(err)
	}
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)

	var persistedSize int64
	svc := New(nil, Deps{
		Storage: StorageDeps{
			GeneratedFileByteLimit: func(*gorm.DB) (int64, error) { return int64(256 << 20), nil },
			StoreGeneratedResourceFile: func(_ context.Context, _ *gorm.DB, userID, mime, filePath string, size int64, _, _ int, _ int64) (generationdto.StoredResource, error) {
				info, statErr := os.Stat(filePath)
				if statErr != nil || info.Size() != size {
					t.Fatalf("invalid streamed file %s size=%d err=%v", filePath, size, statErr)
				}
				persistedSize = size
				return generationdto.StoredResource{
					ID: "res-vid-stream", URL: "/api/resources/res-vid-stream/file", StorageKey: "resource:res-vid-stream",
					Bytes: size, MimeType: mime,
				}, nil
			},
		},
		Runtime: RuntimeDeps{Pool: pool},
	})
	task := &generationdto.Task{ID: "task-stream-ep", UserID: "user-1"}
	ctx := context.WithValue(context.Background(), generationsvc.MediaExecutionTaskKey{}, generationsvc.MediaExecution{Task: task})

	out, err := svc.RunDeclarativeProtocolTask(nil, ctx, channelsvc.Input{
		Mode:   "video",
		Prompt: "stream ocean",
		Config: channelsvc.Config{BaseURL: server.URL, APIKey: "k", Model: "m"},
	}, adapter)
	if err != nil {
		t.Fatalf("RunDeclarativeProtocolTask failed: %v", err)
	}
	if persistedSize != videoSize {
		t.Fatalf("persistedSize=%d want=%d", persistedSize, videoSize)
	}
	videoURL, err := VideoURLFromDeclarativeResult(out)
	if err != nil || videoURL != "/api/resources/res-vid-stream/file" {
		t.Fatalf("unexpected videoURL=%q err=%v", videoURL, err)
	}
	assertStreamTempClean(t, streamDir)
}

// REG-H-06 对抗测试：声明式协议下载第三方签名 URL 时绝不附带渠道 Authorization / 自定义头，
// 同源结果 URL 正常携带；同时验证 data: URL 走流式临时文件落库、显式端口缺失即报错绝不走 context 暗道，
// 以及独立结果端点直传分支保留 result.Usage。
func TestDeclarativeMediaDownloadAuthIsolationAndExplicitStreamPort(t *testing.T) {
	setTestPrivateUpstreams(t)
	streamDir := useIsolatedMediaStreamDir(t)

	var sameOriginAuth, sameOriginCustom string
	sameOriginServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sameOriginAuth = r.Header.Get("Authorization")
		sameOriginCustom = r.Header.Get("X-Channel-Trace")
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nsame-origin-bytes"))
	}))
	defer sameOriginServer.Close()

	var externalAuth, externalCustom string
	externalCDN := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		externalAuth = r.Header.Get("Authorization")
		externalCustom = r.Header.Get("X-Channel-Trace")
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nexternal-cdn-bytes"))
	}))
	defer externalCDN.Close()

	pool := outbound.NewPool()
	t.Cleanup(pool.Close)

	var streamedPaths []string
	svc := New(nil, Deps{
		Storage: StorageDeps{
			GeneratedFileByteLimit: func(*gorm.DB) (int64, error) { return int64(32 << 20), nil },
			StoreGeneratedResourceFile: func(_ context.Context, _ *gorm.DB, userID, mime, filePath string, size int64, _, _ int, _ int64) (generationdto.StoredResource, error) {
				streamedPaths = append(streamedPaths, filePath)
				return generationdto.StoredResource{
					ID: "res-auth-test", URL: "/api/resources/res-auth-test/file", StorageKey: "resource:res-auth-test",
					Bytes: size, MimeType: mime,
				}, nil
			},
		},
		Runtime: RuntimeDeps{Pool: pool},
	})
	task := &generationdto.Task{ID: "task-auth", UserID: "user-1"}
	ctx := context.WithValue(context.Background(), generationsvc.MediaExecutionTaskKey{}, generationsvc.MediaExecution{Task: task})
	transport := generationsvc.ProtocolTransportConfig{
		BaseURL: sameOriginServer.URL,
		APIKey:  "sk-secret-channel-key",
		Headers: []outbound.OutboundHeader{{Name: "X-Channel-Trace", Value: "chan-trace-1"}},
	}

	// 1. 第三方签名 URL：绝不附带 Authorization 或渠道自定义头。
	if _, err := svc.declarativeMediaItem(nil, ctx, transport, protocol.MediaReference{
		URL: externalCDN.URL + "/signed/out.png?X-Amz-Signature=deadbeef", MIMEType: "image/png",
	}); err != nil {
		t.Fatalf("external download failed: %v", err)
	}
	if externalAuth != "" || externalCustom != "" {
		t.Fatalf("external signed URL leaked channel credentials: Authorization=%q X-Channel-Trace=%q", externalAuth, externalCustom)
	}

	// 2. 同源 URL：正常携带 Authorization 与渠道自定义头。
	if _, err := svc.declarativeMediaItem(nil, ctx, transport, protocol.MediaReference{
		URL: sameOriginServer.URL + "/v1/files/out.png", MIMEType: "image/png",
	}); err != nil {
		t.Fatalf("same-origin download failed: %v", err)
	}
	if sameOriginAuth != "Bearer sk-secret-channel-key" || sameOriginCustom != "chan-trace-1" {
		t.Fatalf("same-origin URL missing auth/headers: Authorization=%q X-Channel-Trace=%q", sameOriginAuth, sameOriginCustom)
	}

	// 3. data: URL 复用流式临时文件落库且零临时文件残留。
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\ninline-data"))
	if _, err := svc.declarativeMediaItem(nil, ctx, transport, protocol.MediaReference{DataURL: dataURL, MIMEType: "image/png"}); err != nil {
		t.Fatalf("data url stream persist failed: %v", err)
	}
	if len(streamedPaths) != 3 {
		t.Fatalf("expected 3 streamed file persists, got %d", len(streamedPaths))
	}
	assertStreamTempClean(t, streamDir)

	// 4. 缺失显式 StoreGeneratedResourceFile 端口时，storeTaskResultMediaFile 直接显式报错，绝不走隐式 context 暗道。
	noFilePortSvc := New(nil, Deps{
		Storage: StorageDeps{
			GeneratedFileByteLimit: func(*gorm.DB) (int64, error) { return int64(32 << 20), nil },
			StoreGeneratedResource: func(context.Context, *gorm.DB, string, string, []byte, int, int, int64) (generationdto.StoredResource, error) {
				t.Fatal("must not fall back to StoreGeneratedResource context channel")
				return generationdto.StoredResource{}, nil
			},
		},
	})
	streamFile, err := storagesvc.StreamToTempFile(bytes.NewReader([]byte("abc")), 1024, "port-check")
	if err != nil {
		t.Fatalf("StreamToTempFile: %v", err)
	}
	defer streamFile.CloseAndRemove()
	if _, err := noFilePortSvc.storeTaskResultMediaFile(ctx, nil, task, "video/mp4", streamFile, generationsvc.ResultMediaMeta{}); err == nil {
		t.Fatal("expected explicit error when StoreGeneratedResourceFile is nil")
	}
	streamFile.CloseAndRemove()

	// 5. 独立结果端点直传分支保留 result.Usage。
	adapter, err := protocol.LoadManifest([]byte(resultEndpointManifest("video", true)))
	if err != nil {
		t.Fatal(err)
	}
	resultServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'})
	}))
	defer resultServer.Close()
	out, err := svc.finishProtocolAdapterResult(nil, ctx, channelsvc.Input{
		Mode:   "video",
		Config: channelsvc.Config{BaseURL: resultServer.URL, APIKey: "k", Model: "m"},
	}, adapter, protocol.GenerationRequest{Model: "m"}, "video", "job-usage", &protocol.Result{
		Usage: map[string]any{"total_tokens": 1234},
	})
	if err != nil {
		t.Fatalf("finishProtocolAdapterResult: %v", err)
	}
	usage, ok := out["usage"].(map[string]any)
	if !ok || usage["total_tokens"] != 1234 {
		t.Fatalf("direct result endpoint lost usage: %#v", out)
	}
	assertStreamTempClean(t, streamDir)
}

func TestStreamAdminBatchQueryFailedVideoTasksRecoversPanic(t *testing.T) {
	svc := New(nil, Deps{
		Admin: AdminDeps{
			AdminCheck: func(Actor) error { return nil },
		},
		Logs: LogDeps{
			LookupLogMeta: func(_ *gorm.DB, logID string) (generationdto.APICallLogMeta, bool, error) {
				if logID == "log-panic" {
					panic("simulated worker panic")
				}
				return generationdto.APICallLogMeta{}, false, nil
			},
		},
	})
	res, err := svc.AdminBatchQueryFailedVideoTasks(context.Background(), Actor{ID: "admin-1", Role: "admin"}, []string{"log-panic", "log-missing"})
	if err != nil {
		t.Fatalf("AdminBatchQueryFailedVideoTasks failed: %v", err)
	}
	if len(res.Items) != 2 || res.Failed != 1 || res.Skipped != 1 {
		t.Fatalf("unexpected batch result after panic recovery: %+v", res)
	}
	if res.Items[0].LogID != "log-panic" || res.Items[0].Error == "" {
		t.Fatalf("expected panicked item to carry error, got %+v", res.Items[0])
	}
}

func TestStreamAdminRecoverVideoTaskByURLAndCleanup(t *testing.T) {
	setTestPrivateUpstreams(t)
	streamDir := useIsolatedMediaStreamDir(t)
	store := openTestStore(t)

	mp4Bytes := append([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, bytes.Repeat([]byte{0x5a}, 8192)...)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.mp4":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(mp4Bytes)
		case "/not-video.txt":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("plain text not a video"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	task := &generationdto.Task{
		ID:     "task-recover-stream-1",
		UserID: "u-rec",
		Type:   "canvas_video",
		Status: taskstate.TaskStatusFailed,
	}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		t.Fatal(err)
	}

	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	var storedViaFile int64
	svc := New(store, Deps{
		Admin: AdminDeps{AdminCheck: func(Actor) error { return nil }},
		Logs: LogDeps{
			LookupLogMeta: func(_ *gorm.DB, logID string) (generationdto.APICallLogMeta, bool, error) {
				return generationdto.APICallLogMeta{
					ID: logID, UserID: task.UserID, TaskID: task.ID, Capability: "video",
				}, true, nil
			},
		},
		Storage: StorageDeps{
			GeneratedFileByteLimit: func(*gorm.DB) (int64, error) { return int64(64 << 20), nil },
			StoreGeneratedResourceFile: func(_ context.Context, _ *gorm.DB, userID, mime, filePath string, size int64, _, _ int, _ int64) (generationdto.StoredResource, error) {
				if mime != "video/mp4" {
					t.Fatalf("expected detected mime video/mp4, got %q", mime)
				}
				storedViaFile = size
				return generationdto.StoredResource{
					ID: "res-rec-1", URL: "/api/resources/res-rec-1/file", StorageKey: "resource:res-rec-1",
					Bytes: size, MimeType: mime,
				}, nil
			},
		},
		Runtime: RuntimeDeps{Pool: pool},
	})

	// 1. 非视频文件应被头探针拒绝且临时目录零残留。
	if _, err := svc.AdminRecoverVideoByURL(context.Background(), Actor{ID: "admin", Role: "admin"}, "log-1", server.URL+"/not-video.txt", "", false); err == nil {
		t.Fatal("expected non-video payload to be rejected")
	}
	assertStreamTempClean(t, streamDir)

	// 2. 合法 MP4 视频应经受控临时文件流式落库并清理临时文件。
	res, err := svc.AdminRecoverVideoByURL(context.Background(), Actor{ID: "admin", Role: "admin"}, "log-1", server.URL+"/ok.mp4", "up-rec-1", false)
	if err != nil {
		t.Fatalf("AdminRecoverVideoByURL failed: %v", err)
	}
	if !res.Recovered || storedViaFile != int64(len(mp4Bytes)) {
		t.Fatalf("unexpected recovery result=%+v storedViaFile=%d", res, storedViaFile)
	}
	assertStreamTempClean(t, streamDir)
}

func TestCleanupTaskContentsAdvisoryLockSkipsWhenHeld(t *testing.T) {
	store := openTestStore(t)
	svc := New(store, Deps{})

	acquired := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := database.TryWithAdvisoryLock(context.Background(), store, "task-content-cleanup", func(context.Context) error {
			close(acquired)
			<-release
			return nil
		})
		done <- err
	}()
	<-acquired

	svc.cleanupTaskContentsOnce(context.Background(), store.NowFunc())

	close(release)
	if err := <-done; err != nil {
		t.Fatalf("lock holder err: %v", err)
	}
}

type infiniteReader struct{}

func (infiniteReader) Read(p []byte) (int, error) {
	for index := range p {
		p[index] = 1
	}
	return len(p), nil
}
