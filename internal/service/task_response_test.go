package service

import (
	"encoding/json"
	"testing"
	"time"

	"mfncanvas/internal/model"
)

func TestUnifiedTaskPublicResponseMapsSucceededToCompleted(t *testing.T) {
	now := time.Now()
	input, err := withTaskExecEnvelope(map[string]any{"prompt": "hi"}, taskExecEnvelope{
		Source: "canvas", SourceID: "p1", NodeID: "n1", Mode: "image", ModelKey: "m1",
	})
	if err != nil {
		t.Fatal(err)
	}
	resultRaw, _ := json.Marshal(map[string]any{"url": "https://example.com/a.png"})
	task := &model.Task{
		ID:         "task_1",
		Type:       "canvas_image",
		Status:     model.TaskStatusSucceeded,
		Progress:   100,
		Model:      "m1",
		Prompt:     "hi",
		InputJSON:  input,
		ResultJSON: string(resultRaw),
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	out := UnifiedTaskPublicResponse(task)
	if out["status"] != "completed" {
		t.Fatalf("status=%v want completed", out["status"])
	}
	if out["object"] != "canvas.image.task" {
		t.Fatalf("object=%v", out["object"])
	}
	if out["url"] != "https://example.com/a.png" {
		t.Fatalf("url=%v", out["url"])
	}
	if _, ok := out["image_url"]; ok {
		t.Fatalf("image_url must not be mirrored: %#v", out)
	}
	if _, ok := out["video_url"]; ok {
		t.Fatalf("video_url must not be mirrored: %#v", out)
	}
	if _, ok := out["audio_url"]; ok {
		t.Fatalf("audio_url must not be mirrored: %#v", out)
	}
	if _, ok := out["upstreamTaskId"]; ok {
		t.Fatalf("upstreamTaskId must not be mirrored: %#v", out)
	}
	if out["source"] != "canvas" || out["sourceId"] != "p1" || out["nodeId"] != "n1" {
		t.Fatalf("source/node missing: %#v", out)
	}
	if _, ok := out["created_at"]; ok {
		t.Fatalf("created_at must not be mirrored: %#v", out)
	}
	if _, ok := out["task_id"]; ok {
		t.Fatalf("task_id must not be exposed: %#v", out)
	}
	if _, ok := out["taskId"]; ok {
		t.Fatalf("taskId must not be exposed: %#v", out)
	}
}

func TestUnifiedTaskPublicResponseProviderRequestIdAndError(t *testing.T) {
	now := time.Now()
	task := &model.Task{
		ID:                "task_up",
		Type:              "video",
		Status:            model.TaskStatusFailed,
		ProviderRequestID: "prov-123",
		Error:             "upstream failed",
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	out := UnifiedTaskPublicResponse(task)
	if out["providerRequestId"] != "prov-123" {
		t.Fatalf("providerRequestId=%v", out["providerRequestId"])
	}
	if out["error"] != "upstream failed" {
		t.Fatalf("error=%#v want string", out["error"])
	}
	if _, ok := out["errorDetail"]; ok {
		t.Fatalf("errorDetail must not be exposed: %#v", out)
	}
}

func TestUnifiedTaskPublicResponseDropsLeftoverResultMirrors(t *testing.T) {
	now := time.Now()
	resultRaw, _ := json.Marshal(map[string]any{
		"url":            "https://example.com/a.mp4",
		"video_url":      "https://example.com/a.mp4",
		"image_url":      "https://example.com/a.png",
		"audio_url":      "https://example.com/a.mp3",
		"data":           []map[string]any{{"url": "https://example.com/a.mp4"}},
		"upstreamTaskId": "up-1",
		"taskId":         "proto-task-1",
		"task_id":        "proto-task-snake",
		"requestId":      "req-camel",
		"request_id":     "req-snake",
		"response":       map[string]any{"ok": true},
	})
	task := &model.Task{
		ID:         "task_2",
		Type:       "video",
		Status:     model.TaskStatusSucceeded,
		Progress:   100,
		ResultJSON: string(resultRaw),
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	out := UnifiedTaskPublicResponse(task)
	if out["url"] != "https://example.com/a.mp4" {
		t.Fatalf("url=%v", out["url"])
	}
	for _, key := range []string{
		"video_url", "image_url", "audio_url", "data",
		"upstreamTaskId", "taskId", "task_id", "requestId", "request_id", "response",
	} {
		if _, ok := out[key]; ok {
			t.Fatalf("%s must not be mirrored: %#v", key, out)
		}
	}
}

func TestParseTaskExecEnvelopeRoundTrip(t *testing.T) {
	raw, err := withTaskExecEnvelope(map[string]any{"config": map[string]any{"model": "x"}}, taskExecEnvelope{
		ModelKey: "x",
		Mode:     "text",
		Stream:   true,
		Custom:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	exec := parseTaskExecEnvelope(raw)
	if exec.ModelKey != "x" || exec.Mode != "text" || !exec.Stream || !exec.Custom {
		t.Fatalf("exec=%#v", exec)
	}
	input := parseTaskInputMap(raw)
	if _, ok := input[taskExecEnvelopeKey]; !ok {
		t.Fatal("missing _exec")
	}
	if cfg, _ := input["config"].(map[string]any); cfg["model"] != "x" {
		t.Fatalf("config=%v", input["config"])
	}
}
