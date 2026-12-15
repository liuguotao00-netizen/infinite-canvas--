package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsClientVideoTaskID(t *testing.T) {
	if !isClientVideoTaskID("client_video_task_abc") {
		t.Fatal("expected client video task prefix")
	}
	if isClientVideoTaskID("task-abc") {
		t.Fatal("ordinary task id must not match")
	}
}

func TestAIVideoClientStubDoesNotExposeTaskID(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/ai/videos/client_video_task_stub", nil)
	AIVideo(rec, req, "client_video_task_stub")

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	var data map[string]any
	if err := json.Unmarshal(envelope.Data, &data); err != nil {
		t.Fatal(err)
	}
	if _, ok := data["task_id"]; ok {
		t.Fatalf("task_id must not appear in client stub: %#v", data)
	}
	if data["id"] != "client_video_task_stub" {
		t.Fatalf("unexpected id: %#v", data["id"])
	}
}