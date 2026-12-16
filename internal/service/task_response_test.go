package service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"mfncanvas/internal/model"
)

func TestTaskSummaryKeepsSucceededAndHidesRootMedia(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	input, err := withTaskExecEnvelope(map[string]any{
		"prompt": "hi",
		"metadata": map[string]any{
			"chapterId":  "ch-1",
			"shotId":     "shot-1",
			"batchId":    "batch-1",
			"batchIndex": 1,
			"batchCount": 3,
		},
	}, taskExecEnvelope{
		Source: "canvas", SourceID: "p1", NodeID: "n1", Mode: "image", ModelKey: "m1",
	})
	if err != nil {
		t.Fatal(err)
	}
	resultRaw, _ := json.Marshal(map[string]any{
		"mode": "image",
		"media": []any{
			map[string]any{"mediaType": "image", "dataUrl": "/api/resources/a/file", "storageKey": "resource:a", "width": 1920, "height": 1080, "bytes": 1200, "mimeType": "image/png"},
			map[string]any{"mediaType": "image", "dataUrl": "/api/resources/b/file", "storageKey": "resource:b", "width": 1280, "height": 720, "bytes": 800, "mimeType": "image/png"},
		},
		"images": []any{
			map[string]any{"dataUrl": "/api/resources/a/file", "storageKey": "resource:a", "width": 1920, "height": 1080, "bytes": 1200, "mimeType": "image/png"},
			map[string]any{"dataUrl": "/api/resources/b/file", "storageKey": "resource:b", "width": 1280, "height": 720, "bytes": 800, "mimeType": "image/png"},
		},
	})
	task := model.Task{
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
	summary := taskSummaryForOutput(task, nil)
	if summary.Status != model.TaskStatusSucceeded {
		t.Fatalf("status=%s want succeeded", summary.Status)
	}
	if summary.Source != "canvas" || summary.SourceID != "p1" {
		t.Fatalf("source=%q sourceId=%q", summary.Source, summary.SourceID)
	}
	if summary.ClientContext == nil || summary.ClientContext.NodeID != "n1" || summary.ClientContext.BatchID != "batch-1" || summary.ClientContext.BatchIndex != 1 || summary.ClientContext.BatchCount != 3 {
		t.Fatalf("clientContext=%+v", summary.ClientContext)
	}
	if summary.ResultState != taskResultReady {
		t.Fatalf("resultState=%s", summary.ResultState)
	}
	if len(summary.Outputs) != 2 || summary.Outputs[0].MediaType != "image" || summary.Outputs[0].ProviderArtifactRef != "resource:a" {
		t.Fatalf("outputs=%+v", summary.Outputs)
	}
	if summary.Outputs[0].MaterializedAssetId != "" {
		t.Fatalf("materializedAssetId=%q", summary.Outputs[0].MaterializedAssetId)
	}
	payload := mustSummaryJSON(t, summary)
	for _, key := range []string{"url", "bytes", "image_urls", "image_url", "video_url", "audio_url", "task_id", "taskId", "video_id", "videoId", "chapterId", "shotId", "errorDetail", "object"} {
		if _, ok := payload[key]; ok {
			t.Fatalf("root %s must be absent: %#v", key, payload)
		}
	}
	result := mustResultJSON(t, summary.ResultJSON)
	if _, ok := result["url"]; ok {
		t.Fatalf("resultJson root url must be absent: %#v", result)
	}
	media, _ := result["media"].([]any)
	if len(media) != 2 {
		t.Fatalf("resultJson media=%#v", media)
	}
}

func TestTaskSummaryProviderRequestIdAndFailedError(t *testing.T) {
	now := time.Now().UTC()
	task := model.Task{
		ID:                "task_up",
		Type:              "video",
		Status:            model.TaskStatusFailed,
		ProviderRequestID: "prov-123",
		Error:             "upstream failed",
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	summary := taskSummaryForOutput(task, nil)
	if summary.ProviderRequestID != "prov-123" {
		t.Fatalf("providerRequestId=%q", summary.ProviderRequestID)
	}
	if summary.Error != "upstream failed" {
		t.Fatalf("error=%q", summary.Error)
	}
	if summary.ResultState != taskResultFailedPermanent {
		t.Fatalf("resultState=%s", summary.ResultState)
	}
	payload := mustSummaryJSON(t, summary)
	if payload["error"] != "upstream failed" {
		t.Fatalf("error json=%#v", payload["error"])
	}
	if _, ok := payload["errorDetail"]; ok {
		t.Fatalf("errorDetail must not be exposed: %#v", payload)
	}
	if payload["status"] != "failed" {
		t.Fatalf("status=%v", payload["status"])
	}
}

func TestTaskSummaryDropsIdentityKeysFromResult(t *testing.T) {
	now := time.Now().UTC()
	resultRaw, _ := json.Marshal(map[string]any{
		"mode": "video",
		"media": []any{
			map[string]any{"mediaType": "video", "dataUrl": "https://example.com/a.mp4", "storageKey": "resource:v1", "bytes": 9},
		},
		"video":          map[string]any{"dataUrl": "https://example.com/a.mp4", "storageKey": "resource:v1", "bytes": 9},
		"url":            "https://example.com/a.mp4",
		"video_url":      "https://example.com/a.mp4",
		"image_url":      "https://example.com/a.png",
		"audio_url":      "https://example.com/a.mp3",
		"bytes":          9,
		"data":           []any{map[string]any{"url": "https://example.com/nested.mp4"}},
		"upstreamTaskId": "up-1",
		"taskId":         "proto-task-1",
		"task_id":        "proto-task-snake",
		"video_id":       "vid-1",
		"videoId":        "vid-camel",
		"requestId":      "req-camel",
		"request_id":     "req-snake",
		"response":       map[string]any{"task_id": "inside", "ok": true},
	})
	task := model.Task{
		ID:                "task_2",
		Type:              "video",
		Status:            model.TaskStatusSucceeded,
		Progress:          100,
		ProviderRequestID: "prov-keep",
		ResultJSON:        string(resultRaw),
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	summary := taskSummaryForOutput(task, nil)
	if summary.ProviderRequestID != "prov-keep" {
		t.Fatalf("providerRequestId=%q", summary.ProviderRequestID)
	}
	if len(summary.Outputs) != 1 || summary.Outputs[0].MediaType != "video" || summary.Outputs[0].ProviderArtifactRef != "resource:v1" {
		t.Fatalf("outputs=%+v", summary.Outputs)
	}
	payload := mustSummaryJSON(t, summary)
	for _, key := range []string{
		"url", "bytes", "image_urls", "video_url", "image_url", "audio_url", "data",
		"upstreamTaskId", "taskId", "task_id", "video_id", "videoId", "requestId", "request_id", "response",
	} {
		if _, ok := payload[key]; ok {
			t.Fatalf("root %s must be absent: %#v", key, payload)
		}
	}
	encoded, _ := json.Marshal(payload)
	if strings.Contains(string(encoded), "vid-1") || strings.Contains(string(encoded), "proto-task") || strings.Contains(string(encoded), "req-snake") {
		t.Fatalf("identity leaked into public json: %s", encoded)
	}
	result := mustResultJSON(t, summary.ResultJSON)
	if _, ok := result["url"]; ok {
		t.Fatalf("result root url must be stripped: %#v", result)
	}
	for _, key := range []string{"task_id", "taskId", "video_id", "videoId", "upstreamTaskId", "requestId", "request_id", "response"} {
		if _, ok := result[key]; ok {
			t.Fatalf("resultJson kept %s: %#v", key, result)
		}
	}
}

func TestTaskSummaryOmitsErrorUnlessFailed(t *testing.T) {
	now := time.Now().UTC()
	summary := taskSummaryForOutput(model.Task{
		ID: "task-ok", Type: "canvas_image", Status: model.TaskStatusSucceeded, Error: "upstream timeout 504",
		CreatedAt: now, UpdatedAt: now,
	}, nil)
	if summary.Error != "" {
		t.Fatalf("succeeded error=%q", summary.Error)
	}
	payload := mustSummaryJSON(t, summary)
	if _, ok := payload["error"]; ok {
		t.Fatalf("succeeded marshaled error: %#v", payload["error"])
	}
	blank := taskSummaryForOutput(model.Task{
		ID: "task-empty", Type: "canvas_image", Status: model.TaskStatusFailed, Error: "   ",
		CreatedAt: now, UpdatedAt: now,
	}, nil)
	if blank.Error != "" {
		t.Fatalf("blank error=%q", blank.Error)
	}
	if _, ok := mustSummaryJSON(t, blank)["error"]; ok {
		t.Fatal("blank failed error was marshaled")
	}
}

func TestTaskSummaryBillingAndClientContext(t *testing.T) {
	now := time.Now().UTC()
	charged := int64(1_500_000)
	order := &model.BillingOrder{
		AmountMicrocredits:         2_000_000,
		ReservedAmountMicrocredits: 2_000_000,
		ActualAmountMicrocredits:   charged,
		RefundedAmountMicrocredits: 500_000,
		Status:                     model.BillingStatusSettled,
		ProviderRequestID:          "from-order",
	}
	input := `{"nodeId":"node-2","source":"workflow","sourceId":"proj-2","metadata":{"chapterId":"nope","domainProjectId":"drama"}}`
	summary := taskSummaryForOutput(model.Task{
		ID: "task-bill", Type: "canvas_image", Status: model.TaskStatusSucceeded, InputJSON: input,
		CreatedAt: now, UpdatedAt: now,
	}, order)
	if summary.ProviderRequestID != "from-order" {
		t.Fatalf("providerRequestId=%q", summary.ProviderRequestID)
	}
	if summary.Billing == nil || summary.Billing.Status != model.BillingStatusSettled || summary.Billing.ChargedMicrocredits == nil || *summary.Billing.ChargedMicrocredits != charged {
		t.Fatalf("billing=%+v", summary.Billing)
	}
	if summary.Billing.ReservedMicrocredits != 2_000_000 || summary.Billing.RefundedMicrocredits != 500_000 {
		t.Fatalf("billing amounts=%+v", summary.Billing)
	}
	if summary.Source != "workflow" || summary.SourceID != "proj-2" || summary.ClientContext == nil || summary.ClientContext.NodeID != "node-2" {
		t.Fatalf("source/context source=%q id=%q ctx=%+v", summary.Source, summary.SourceID, summary.ClientContext)
	}
	encoded, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "chapterId") || strings.Contains(string(encoded), "domainProjectId") || strings.Contains(string(encoded), "drama") {
		t.Fatalf("drama fields leaked: %s", encoded)
	}
	running := taskBillingSummary(model.BillingOrder{Status: model.BillingStatusRunning, ReservedAmountMicrocredits: 10})
	if running.ChargedMicrocredits != nil {
		t.Fatal("running order must not expose charged amount")
	}
}

func TestTaskSummaryForOutputNil(t *testing.T) {
	summary := TaskSummaryForOutput(nil)
	if summary.ID != "" || summary.Status != "" {
		t.Fatalf("nil summary=%+v", summary)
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

func mustSummaryJSON(t *testing.T, summary TaskSummary) map[string]any {
	t.Helper()
	raw, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

func mustResultJSON(t *testing.T, raw string) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatalf("resultJson: %v", err)
	}
	return payload
}
