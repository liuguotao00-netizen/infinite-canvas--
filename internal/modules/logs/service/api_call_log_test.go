package service

import (
	"encoding/json"

	"strings"
	"testing"
)

func TestSuccessResponseDoesNotGetFailureReasonPrefix(t *testing.T) {
	cleaned := NormalizeAPICallResponseLog(`{"message":"ok","data":[]}`, "", false)
	if strings.Contains(cleaned, "失败原因") {
		t.Fatalf("success response should not add failure reason: %s", cleaned)
	}
	failed := NormalizeAPICallResponseLog(`{"message":"bad request"}`, "invalid", true)
	if !strings.HasPrefix(failed, "失败原因:") {
		t.Fatalf("failed response should have failure reason: %s", failed)
	}
}

func TestExtractAPICallFailureReasonSuccessJSON(t *testing.T) {
	var payload map[string]any
	if err := json.Unmarshal([]byte(`{"message":"ok"}`), &payload); err != nil {
		t.Fatal(err)
	}
	if reason := extractAPICallFailureReason(`{"message":"ok"}`, nil); reason != "" {
		t.Fatalf("success should not produce failure reason: %s", reason)
	}
}
