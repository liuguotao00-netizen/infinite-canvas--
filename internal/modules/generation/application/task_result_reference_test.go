package application

import (
	"context"
	"encoding/base64"
	"encoding/json"
	generationsvc "mfncanvas/internal/modules/generation/service"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"strings"
	"testing"
)

func TestTaskResultReferencesReplaceDataURL(t *testing.T) {
	payload := base64.StdEncoding.EncodeToString([]byte("png"))
	dataURL := "data:image/png;base64," + payload
	task := &generationdto.Task{ID: "task-1", UserID: "user-1"}
	stored := 0
	result, err := taskResultReferencesOnly(context.Background(), task, map[string]any{
		"url":        dataURL,
		"image_urls": []any{dataURL, "https://cdn.example/b.png"},
		"mimeType":   "image/png",
		"response": map[string]any{
			"images": []any{map[string]any{"dataUrl": dataURL, "url": dataURL, "b64_json": payload}},
		},
	}, func(_ context.Context, task *generationdto.Task, mime string, data []byte, meta generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
		stored++
		if task.ID != "task-1" || mime != "image/png" || string(data) != "png" {
			t.Fatalf("store task=%s mime=%s data=%q", task.ID, mime, data)
		}
		return generationsvc.StoredResultRef{
			Url: "https://files.example/a.png", StorageKey: "resource:obj-1",
			Bytes: 3, MimeType: "image/png", Width: 12, Height: 8,
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if stored != 1 {
		t.Fatalf("stored=%d", stored)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "data:") || strings.Contains(text, "base64") || strings.Contains(text, payload) {
		t.Fatalf("embedded payload remained: %s", text)
	}
	if result["url"] != "https://files.example/a.png" || result["storageKey"] != "resource:obj-1" {
		t.Fatalf("result=%v", result)
	}
	if result["width"] != 12 || result["height"] != 8 || result["bytes"] != int64(3) {
		// JSON round-trip may leave numbers as float64 when re-read; here they stay as we set.
		if !(generationsvc.MapInt(result, "width") == 12 && generationsvc.MapInt(result, "height") == 8) {
			t.Fatalf("meta missing result=%v", result)
		}
	}
	urls, _ := result["image_urls"].([]any)
	if len(urls) != 2 || urls[0] != "https://files.example/a.png" || urls[1] != "https://cdn.example/b.png" {
		t.Fatalf("image_urls=%v", urls)
	}
}

func TestTaskResultReferencesKeepHTTPWithoutUpload(t *testing.T) {
	result, err := taskResultReferencesOnly(context.Background(), &generationdto.Task{ID: "task-2", UserID: "user-1"}, map[string]any{
		"url":        "https://cdn.example/a.png",
		"image_urls": []string{"https://cdn.example/a.png"},
		"text":       "hello",
	}, func(_ context.Context, _ *generationdto.Task, _ string, _ []byte, _ generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
		t.Fatal("http result must not be uploaded")
		return generationsvc.StoredResultRef{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if result["url"] != "https://cdn.example/a.png" || result["text"] != "hello" {
		t.Fatalf("result=%v", result)
	}
}

func TestTaskResultReferencesRejectUnstoredPayload(t *testing.T) {
	_, err := taskResultReferencesOnly(context.Background(), &generationdto.Task{ID: "task-3", UserID: "user-1"}, map[string]any{
		"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("png")),
	}, func(_ context.Context, _ *generationdto.Task, _ string, _ []byte, _ generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
		return generationsvc.StoredResultRef{}, errTestStore
	})
	if err == nil || !strings.Contains(err.Error(), "存储") {
		t.Fatalf("err=%v", err)
	}
}

func TestTaskResultReferencesPropagateExistingMeta(t *testing.T) {
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("png"))
	var got generationsvc.ResultMediaMeta
	_, err := taskResultReferencesOnly(context.Background(), &generationdto.Task{ID: "task-4", UserID: "user-1"}, map[string]any{
		"dataUrl":    dataURL,
		"width":      1024,
		"height":     768,
		"durationMs": 0,
	}, func(_ context.Context, _ *generationdto.Task, _ string, _ []byte, meta generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
		got = meta
		return generationsvc.StoredResultRef{Url: "/api/resources/x/file", StorageKey: "resource:x", Bytes: 3, MimeType: "image/png", Width: 1024, Height: 768}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Width != 1024 || got.Height != 768 {
		t.Fatalf("meta=%+v", got)
	}
}

var errTestStore = errString("对象存储未启用")

type errString string

func (err errString) Error() string { return string(err) }
