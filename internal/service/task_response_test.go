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
	resultRaw, _ := json.Marshal(map[string]any{"url": "https://example.com/a.png", "image_url": "https://example.com/a.png"})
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
	if out["image_url"] != "https://example.com/a.png" {
		t.Fatalf("image_url=%v", out["image_url"])
	}
	if out["source"] != "canvas" || out["nodeId"] != "n1" {
		t.Fatalf("source/node missing: %#v", out)
	}
}

func TestParseTaskExecEnvelopeRoundTrip(t *testing.T) {
	raw, err := withTaskExecEnvelope(map[string]any{"config": map[string]any{"model": "x"}}, taskExecEnvelope{
		ContentType: "application/json",
		RequestBody: `{"prompt":"a"}`,
		ModelKey:    "x",
		Mode:        "text",
		Stream:      true,
		Custom:      true,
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
