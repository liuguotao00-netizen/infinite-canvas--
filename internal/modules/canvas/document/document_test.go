package document

import (
	"encoding/json"
	"testing"

	"mfncanvas/internal/platform/kernel"
)

// TestApplyOperationsHandlesNullAndViewport 覆盖两类易回归语义：
// 1) set_field 写入 null 表示删除字段，而不是保存显式 null；
// 2) viewport 属于白名单字段，可随增量协议同步且受 beforeValue 冲突校验保护。
func TestApplyOperationsHandlesNullAndViewport(t *testing.T) {
	payload := map[string]json.RawMessage{
		"id":           json.RawMessage(`"canvas-1"`),
		"nodes":        json.RawMessage(`[]`),
		"connections":  json.RawMessage(`[]`),
		"activeChatId": json.RawMessage(`"chat-1"`),
	}
	ops := []Operation{
		{
			Type:        "set_field",
			Field:       "viewport",
			Value:       json.RawMessage(`{"x":12,"y":34,"k":1.5}`),
			BeforeValue: json.RawMessage(`null`),
		},
		{
			Type:        "set_field",
			Field:       "activeChatId",
			Value:       json.RawMessage(`null`),
			BeforeValue: json.RawMessage(`"chat-1"`),
		},
	}
	if err := ApplyOperations(payload, ops); err != nil {
		t.Fatalf("apply operations: %v", err)
	}
	var viewport map[string]float64
	if err := json.Unmarshal(payload["viewport"], &viewport); err != nil {
		t.Fatalf("viewport should be stored: %v", err)
	}
	if viewport["x"] != 12 || viewport["y"] != 34 || viewport["k"] != 1.5 {
		t.Fatalf("unexpected viewport: %#v", viewport)
	}
	if _, exists := payload["activeChatId"]; exists {
		t.Fatalf("null set_field should delete the field, payload=%s", payload["activeChatId"])
	}
}

// TestApplyOperationsRejectsStaleFieldBaseline 确保并发修改字段时返回字段冲突，
// 而不是静默覆盖其他写入。
func TestApplyOperationsRejectsStaleFieldBaseline(t *testing.T) {
	payload := map[string]json.RawMessage{
		"id":    json.RawMessage(`"canvas-1"`),
		"nodes": json.RawMessage(`[]`),
		"title": json.RawMessage(`"已被别人修改"`),
	}
	err := ApplyOperations(payload, []Operation{{
		Type:        "set_field",
		Field:       "title",
		Value:       json.RawMessage(`"我的标题"`),
		BeforeValue: json.RawMessage(`"旧标题"`),
	}})
	if err == nil {
		t.Fatal("expected field conflict error")
	}
	appErr, ok := err.(*kernel.AppError)
	if !ok || appErr.Status != 409 || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("expected 409 field conflict, got %#v", err)
	}
}

// TestDiffDocumentsMarksPatchAndBefore 验证 diff 为叶子更新生成最小补丁和基线，
// 这是并发字段合并依赖的协议契约。
func TestDiffDocumentsMarksPatchAndBefore(t *testing.T) {
	before := map[string]any{
		"title":       "A",
		"nodes":       []any{map[string]any{"id": "n1", "metadata": map[string]any{"content": "old", "prompt": "same"}}},
		"connections": []any{},
		"viewport":    map[string]any{"x": 0.0, "y": 0.0, "k": 1.0},
	}
	after := map[string]any{
		"title":       "A",
		"nodes":       []any{map[string]any{"id": "n1", "metadata": map[string]any{"content": "new", "prompt": "same"}}},
		"connections": []any{},
		"viewport":    map[string]any{"x": 10.0, "y": 0.0, "k": 1.0},
	}
	ops := DiffDocuments(before, after)
	if len(ops) != 2 {
		t.Fatalf("expected patch_node and viewport set_field, got %#v", ops)
	}
	if ops[0].Type != "patch_node" || string(ops[0].Patch["metadata.content"]) != `"new"` || string(ops[0].Before["metadata.content"]) != `"old"` {
		t.Fatalf("unexpected node patch: %#v", ops[0])
	}
	if _, hasPrompt := ops[0].Patch["metadata.prompt"]; hasPrompt {
		t.Fatalf("unchanged leaf should not be patched: %#v", ops[0].Patch)
	}
	if ops[1].Type != "set_field" || ops[1].Field != "viewport" {
		t.Fatalf("expected viewport set_field, got %#v", ops[1])
	}
}

// TestApplyOperationsMergesOnlyAdvancingTaskTimestamp 确保任务时间戳仅在新值更晚时覆盖，
// 防止乱序到达的旧轮询结果回退任务状态。
func TestApplyOperationsMergesOnlyAdvancingTaskTimestamp(t *testing.T) {
	payload := map[string]json.RawMessage{
		"nodes":       json.RawMessage(`[{"id":"n1","metadata":{"taskId":"task-1","taskUpdatedAt":"2026-01-02T00:00:00Z"}}]`),
		"connections": json.RawMessage(`[]`),
	}
	err := ApplyOperations(payload, []Operation{{
		Type: "patch_node",
		ID:   "n1",
		Patch: map[string]json.RawMessage{
			"metadata.taskUpdatedAt": json.RawMessage(`"2026-01-01T00:00:00Z"`),
		},
		Before: map[string]json.RawMessage{
			"metadata.taskId":        json.RawMessage(`"task-1"`),
			"metadata.taskUpdatedAt": json.RawMessage(`"2026-01-01T00:00:00Z"`),
		},
	}})
	if err != nil {
		t.Fatalf("older timestamp should be ignored without error: %v", err)
	}
	var nodes []map[string]any
	if err := json.Unmarshal(payload["nodes"], &nodes); err != nil {
		t.Fatal(err)
	}
	metadata := nodes[0]["metadata"].(map[string]any)
	if metadata["taskUpdatedAt"] != "2026-01-02T00:00:00Z" {
		t.Fatalf("stale timestamp must not roll back, got %#v", metadata["taskUpdatedAt"])
	}
}
