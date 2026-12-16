package service

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"mfncanvas/internal/model"
)

func TestTaskResultReferencesReplaceDataURL(t *testing.T) {
	payload := base64.StdEncoding.EncodeToString([]byte("png"))
	dataURL := "data:image/png;base64," + payload
	task := &model.Task{ID: "task-1", UserID: "user-1"}
	stored := 0
	result, err := taskResultReferencesOnly(task, map[string]any{
		"url":        dataURL,
		"image_urls": []any{dataURL, "https://cdn.example/b.png"},
		"mimeType":   "image/png",
		"response": map[string]any{
			"images": []any{map[string]any{"dataUrl": dataURL, "url": dataURL, "b64_json": payload}},
		},
	}, func(task *model.Task, mime string, data []byte) (string, string, error) {
		stored++
		if task.ID != "task-1" || mime != "image/png" || string(data) != "png" {
			t.Fatalf("store task=%s mime=%s data=%q", task.ID, mime, data)
		}
		return "https://files.example/a.png", "server:obj-1", nil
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
	if result["url"] != "https://files.example/a.png" || result["storageKey"] != "server:obj-1" {
		t.Fatalf("result=%v", result)
	}
	urls, _ := result["image_urls"].([]any)
	if len(urls) != 2 || urls[0] != "https://files.example/a.png" || urls[1] != "https://cdn.example/b.png" {
		t.Fatalf("image_urls=%v", urls)
	}
}

func TestTaskResultReferencesKeepHTTPWithoutUpload(t *testing.T) {
	result, err := taskResultReferencesOnly(&model.Task{ID: "task-2", UserID: "user-1"}, map[string]any{
		"url":        "https://cdn.example/a.png",
		"image_urls": []string{"https://cdn.example/a.png"},
		"text":       "hello",
	}, func(*model.Task, string, []byte) (string, string, error) {
		t.Fatal("http result must not be uploaded")
		return "", "", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if result["url"] != "https://cdn.example/a.png" || result["text"] != "hello" {
		t.Fatalf("result=%v", result)
	}
}

func TestTaskResultReferencesRejectUnstoredPayload(t *testing.T) {
	_, err := taskResultReferencesOnly(&model.Task{ID: "task-3", UserID: "user-1"}, map[string]any{
		"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("png")),
	}, func(*model.Task, string, []byte) (string, string, error) {
		return "", "", errTestStore
	})
	if err == nil || !strings.Contains(err.Error(), "存储") {
		t.Fatalf("err=%v", err)
	}
}

var errTestStore = errString("对象存储未启用")

type errString string

func (err errString) Error() string { return string(err) }
