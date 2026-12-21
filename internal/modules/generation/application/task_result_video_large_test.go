package application

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/protocol"
)

func TestDeclarativeMediaPersistsLargeVideoDirectly(t *testing.T) {
	setTestPrivateUpstreams(t)
	videoBytes := make([]byte, generationsvc.MaxProtocolResponseBytes+1024)
	for index := range videoBytes {
		videoBytes[index] = byte(index)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write(videoBytes)
	}))
	defer server.Close()

	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	var storedBytes int
	svc := New(nil, Deps{
		Storage: StorageDeps{
			GeneratedFileByteLimit: func(*gorm.DB) (int64, error) { return int64(256 << 20), nil },
			StoreGeneratedResource: func(_ context.Context, _ *gorm.DB, userID, mime string, data []byte, _, _ int, _ int64) (generationdto.StoredResource, error) {
				storedBytes = len(data)
				return generationdto.StoredResource{
					ID: "res-video", URL: "/api/resources/res-video/file", StorageKey: "resource:res-video",
					Bytes: int64(len(data)), MimeType: mime,
				}, nil
			},
		},
		Runtime: RuntimeDeps{Pool: pool},
	})
	task := &generationdto.Task{ID: "task-video", UserID: "user-1"}
	ctx := context.WithValue(context.Background(), generationsvc.MediaExecutionTaskKey{}, generationsvc.MediaExecution{Task: task})

	item, err := svc.declarativeMediaItem(nil, ctx, generationsvc.ProtocolTransportConfig{}, protocol.MediaReference{URL: server.URL + "/video.mp4", MIMEType: "video/mp4"})
	if err != nil {
		t.Fatalf("declarativeMediaItem: %v", err)
	}
	if storedBytes != len(videoBytes) {
		t.Fatalf("stored bytes = %d, want %d", storedBytes, len(videoBytes))
	}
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
			StoreGeneratedResource: func(context.Context, *gorm.DB, string, string, []byte, int, int, int64) (generationdto.StoredResource, error) {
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
}

type infiniteReader struct{}

func (infiniteReader) Read(p []byte) (int, error) {
	for index := range p {
		p[index] = 1
	}
	return len(p), nil
}
