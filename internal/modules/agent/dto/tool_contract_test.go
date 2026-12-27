package dto

import (
	"encoding/json"
	"testing"
)

// TestToolResultContractJSONFields 固化跨端共享工具结果字段名，防止 Go/TS/Pi 契约漂移。
func TestToolResultContractJSONFields(t *testing.T) {
	ok := false
	retryable := false
	result := ToolResult{
		OK: &ok, Code: "tool_validation_failed", Message: "参数错误",
		ErrorClass: ErrorClassInvalidArguments, ErrorClassLabel: ErrorClassLabel(ErrorClassInvalidArguments),
		Retryable: &retryable, RequiredAction: RequiredActionFixArguments,
		Field: "actions[0].arguments.nodeId", Issue: "invalid_type", Expected: "string",
		Guidance: "使用字符串节点 ID", ExampleArguments: map[string]any{"nodeId": "n1"},
		DiagnosticID: "diag-1", GroupID: "corr-1", Attempt: 1, MaxAttempts: 3,
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	expected := map[string]any{
		"ok": false, "code": "tool_validation_failed", "message": "参数错误",
		"errorClass": "invalid_arguments", "errorClassLabel": "参数错误", "retryable": false,
		"requiredAction": "fix_arguments", "field": "actions[0].arguments.nodeId",
		"issue": "invalid_type", "expected": "string", "guidance": "使用字符串节点 ID",
		"diagnosticId": "diag-1", "groupId": "corr-1", "attempt": float64(1), "maxAttempts": float64(3),
	}
	for key, want := range expected {
		if payload[key] != want {
			t.Fatalf("ToolResult.%s=%v want %v (payload=%v)", key, payload[key], want, payload)
		}
	}
	if example, ok := payload["exampleArguments"].(map[string]any); !ok || example["nodeId"] != "n1" {
		t.Fatalf("exampleArguments missing: %v", payload["exampleArguments"])
	}
	if ErrorClassLabel(ErrorClassStateConflict) != "状态冲突" || ErrorClassLabel("unknown-value") != "未知错误" {
		t.Fatal("低基数错误分类标签漂移")
	}
}
