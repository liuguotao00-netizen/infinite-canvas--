package service

import (
	"encoding/json"
	logsservice "mfncanvas/internal/modules/logs/service"
	"strings"
	"testing"
)

func TestCanvasTextDeliverHardCutUsageOnly(t *testing.T) {
	out := map[string]interface{}{"mode": "text", "text": "hello", "toolCalls": []any{}}
	sse := []byte("data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: {\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n")
	gotOut, usageBody, err := CanvasTextDeliver(out, sse)
	if err != nil {
		t.Fatal(err)
	}
	if gotOut["usage"] == nil {
		t.Fatal("expected usage enriched onto out")
	}
	if !json.Valid(usageBody) {
		t.Fatalf("usage body invalid: %q", usageBody)
	}
	if strings.Contains(string(usageBody), "data:") {
		t.Fatalf("hard cut must not return SSE: %s", usageBody)
	}
	var payload map[string]any
	if err := json.Unmarshal(usageBody, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["usage"] == nil {
		t.Fatalf("want usage-only body, got %s", usageBody)
	}
	result := CanvasTextResultPayload(gotOut)
	if _, ok := result["response"]; ok {
		t.Fatal("result must not include response")
	}
	if _, err := json.Marshal(result); err != nil {
		t.Fatal(err)
	}
}

func TestCanvasTextDeliverNoUsageReturnsEmptyBillingBody(t *testing.T) {
	out := map[string]interface{}{"mode": "text", "text": "hi", "toolCalls": []any{}}
	sse := []byte("data: {\"id\":\"x\"}\n\n")
	_, usageBody, err := CanvasTextDeliver(out, sse)
	if err != nil {
		t.Fatal(err)
	}
	if len(usageBody) != 0 {
		t.Fatalf("hard cut: no usage means empty billing body, got %s", usageBody)
	}
}

func TestProviderResponsePayloadsSSEFraming(t *testing.T) {
	for _, end := range []string{"\n", "\r\n", "\r"} {
		body := []byte("data: {" + end + `data: "usage":{"input_tokens":7}}` + end + end + `data: {"id":"partial"}`)
		payloads := logsservice.ProviderResponsePayloads(body)
		if len(payloads) != 1 || payloads[0]["usage"] == nil {
			t.Errorf("%q logged frames = %+v", end, payloads)
		}
	}
}

func TestProviderResponsePayloadsNestedResponseUsage(t *testing.T) {
	raw := []byte(`data: {"type":"response.completed","response":{"usage":{"input_tokens":1,"output_tokens":2}}}` + "\n\n")
	usage := logsservice.UsageMapFromPayloads(logsservice.ProviderResponsePayloads(raw))
	if usage == nil || usage["input_tokens"] == nil {
		t.Fatalf("nested response.usage not lifted: %#v", usage)
	}
}
