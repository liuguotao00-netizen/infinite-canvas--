package document

import (
	"encoding/json"
	"errors"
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

// TestApplyOperationsRejectsLockedNodeWritesUntilExplicitUnlock 锁定节点拒绝普通修改与删除，
// 只允许仅修改 metadata.locked 的解锁操作，且服务端不信任客户端“解锁”声明。
func TestApplyOperationsRejectsLockedNodeWritesUntilExplicitUnlock(t *testing.T) {
	payload := map[string]json.RawMessage{
		"nodes":       json.RawMessage(`[{"id":"n1","type":"image","metadata":{"locked":true,"content":"old","prompt":"p"}}]`),
		"connections": json.RawMessage(`[]`),
	}
	err := ApplyOperations(payload, []Operation{{
		Type: "patch_node", ID: "n1",
		Patch:  map[string]json.RawMessage{"metadata.content": json.RawMessage(`"new"`)},
		Before: map[string]json.RawMessage{"metadata.content": json.RawMessage(`"old"`)},
	}})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("expected locked field conflict, got %v", err)
	}
	err = ApplyOperations(payload, []Operation{{
		Type: "patch_node", ID: "n1",
		Patch: map[string]json.RawMessage{
			"metadata.locked":  json.RawMessage(`false`),
			"metadata.content": json.RawMessage(`"new"`),
		},
		Before: map[string]json.RawMessage{
			"metadata.locked":  json.RawMessage(`true`),
			"metadata.content": json.RawMessage(`"old"`),
		},
	}})
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("mixed unlock+edit must be rejected, got %v", err)
	}
	if err := ApplyOperations(payload, []Operation{{
		Type:     "remove_node",
		ID:       "n1",
		Expected: json.RawMessage(`{"id":"n1","type":"image","metadata":{"locked":true,"content":"old","prompt":"p"}}`),
	}}); !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("locked delete must be rejected, got %v", err)
	}
	if err := ApplyOperations(payload, []Operation{{
		Type: "patch_node", ID: "n1",
		Patch:  map[string]json.RawMessage{"metadata.locked": json.RawMessage(`false`)},
		Before: map[string]json.RawMessage{"metadata.locked": json.RawMessage(`true`)},
	}}); err != nil {
		t.Fatalf("explicit unlock should succeed: %v", err)
	}
	if err := ApplyOperations(payload, []Operation{{
		Type: "patch_node", ID: "n1",
		Patch:  map[string]json.RawMessage{"metadata.content": json.RawMessage(`"new"`)},
		Before: map[string]json.RawMessage{"metadata.content": json.RawMessage(`"old"`)},
	}}); err != nil {
		t.Fatalf("edit after unlock should succeed: %v", err)
	}
}

// TestApplyOperationsRejectsDeletingReferencedSource 删除被其他节点作为帧/蒙版/参考引用的节点
// 返回字段冲突，避免留下悬空引用。
func TestApplyOperationsRejectsDeletingReferencedSource(t *testing.T) {
	source := map[string]any{"id": "src", "type": "image", "metadata": map[string]any{"content": "a"}}
	consumer := map[string]any{"id": "dst", "type": "video", "metadata": map[string]any{"firstFrameNodeId": "src", "references": []any{"src"}}}
	snapshot, _ := json.Marshal([]map[string]any{source, consumer})
	payload := map[string]json.RawMessage{"nodes": snapshot, "connections": json.RawMessage(`[]`)}
	expected, _ := json.Marshal(source)
	err := ApplyOperations(payload, []Operation{{Type: "remove_node", ID: "src", Expected: expected}})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("expected dangling reference conflict, got %v", err)
	}
	// 先移除消费者引用后可正常删除。
	if err := ApplyOperations(payload, []Operation{{
		Type: "patch_node", ID: "dst",
		Patch: map[string]json.RawMessage{
			"metadata.firstFrameNodeId": json.RawMessage(`null`),
			"metadata.references":       json.RawMessage(`[]`),
		},
		Before: map[string]json.RawMessage{
			"metadata.firstFrameNodeId": json.RawMessage(`"src"`),
			"metadata.references":       json.RawMessage(`["src"]`),
		},
	}}); err != nil {
		t.Fatalf("remove reference: %v", err)
	}
	if err := ApplyOperations(payload, []Operation{{Type: "remove_node", ID: "src", Expected: expected}}); err != nil {
		t.Fatalf("delete after clearing reference: %v", err)
	}
}

// TestApplyOperationsStrictlyValidatesLockValues 锁定值必须是布尔；锁定节点只允许仅将 locked 置为 false 的解锁补丁，
// 损坏的非布尔锁值按锁定处理，避免绕过。
func TestApplyOperationsStrictlyValidatesLockValues(t *testing.T) {
	lockedPayload := func() map[string]json.RawMessage {
		return map[string]json.RawMessage{
			"nodes":       json.RawMessage(`[{"id":"n1","type":"image","metadata":{"locked":true,"content":"old"}}]`),
			"connections": json.RawMessage(`[]`),
		}
	}
	var appErr *kernel.AppError
	for name, patch := range map[string]map[string]json.RawMessage{
		"relock true": {"metadata.locked": json.RawMessage(`true`)},
		"string":      {"metadata.locked": json.RawMessage(`"false"`)},
		"null":        {"metadata.locked": json.RawMessage(`null`)},
		"number":      {"metadata.locked": json.RawMessage(`0`)},
	} {
		err := ApplyOperations(lockedPayload(), []Operation{{
			Type: "patch_node", ID: "n1", Patch: patch,
			Before: map[string]json.RawMessage{"metadata.locked": json.RawMessage(`true`)},
		}})
		if !errors.As(err, &appErr) || appErr.Status != 409 {
			t.Fatalf("%s: expected locked conflict, got %v", name, err)
		}
	}
	unlocked := lockedPayload()
	unlocked["nodes"] = json.RawMessage(`[{"id":"n1","type":"image","metadata":{"locked":false,"content":"old"}}]`)
	for _, raw := range []string{`"true"`, `"yes"`, `null`, `1`, `{}`} {
		err := ApplyOperations(unlocked, []Operation{{
			Type: "patch_node", ID: "n1",
			Patch:  map[string]json.RawMessage{"metadata.locked": json.RawMessage(raw)},
			Before: map[string]json.RawMessage{"metadata.locked": json.RawMessage(`false`)},
		}})
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("invalid lock value %s should be rejected with 400, got %v", raw, err)
		}
	}
	corrupt := map[string]json.RawMessage{
		"nodes":       json.RawMessage(`[{"id":"n1","type":"image","metadata":{"locked":"true","content":"old"}}]`),
		"connections": json.RawMessage(`[]`),
	}
	err := ApplyOperations(corrupt, []Operation{{
		Type: "patch_node", ID: "n1",
		Patch:  map[string]json.RawMessage{"metadata.content": json.RawMessage(`"new"`)},
		Before: map[string]json.RawMessage{"metadata.content": json.RawMessage(`"old"`)},
	}})
	if !errors.As(err, &appErr) || appErr.Status != 409 {
		t.Fatalf("non-bool lock value must fail closed, got %v", err)
	}
	badCreate := map[string]json.RawMessage{"nodes": json.RawMessage(`[]`), "connections": json.RawMessage(`[]`)}
	if err := ApplyOperations(badCreate, []Operation{{
		Type: "create_node", Node: json.RawMessage(`{"id":"n2","metadata":{"locked":"false"}}`),
	}}); !errors.As(err, &appErr) || appErr.Status != 400 {
		t.Fatalf("create_node invalid lock should be rejected, got %v", err)
	}
}

// TestApplyOperationsBatchDeleteIsOrderIndependent 共同删除引用者与被引用者按整批最终依赖判断，
// 输入顺序不影响结果；单删被引用节点仍拒绝。
func TestApplyOperationsBatchDeleteIsOrderIndependent(t *testing.T) {
	build := func() map[string]json.RawMessage {
		return map[string]json.RawMessage{
			"nodes":       json.RawMessage(`[{"id":"src","type":"image","metadata":{"content":"a"}},{"id":"consumer","type":"video","metadata":{"firstFrameNodeId":"src","references":["src"]}}]`),
			"connections": json.RawMessage(`[{"id":"edge","fromNodeId":"src","toNodeId":"consumer"}]`),
		}
	}
	removeSrc := Operation{Type: "remove_node", ID: "src", Expected: json.RawMessage(`{"id":"src","type":"image","metadata":{"content":"a"}}`)}
	removeConsumer := Operation{Type: "remove_node", ID: "consumer", Expected: json.RawMessage(`{"id":"consumer","type":"video","metadata":{"firstFrameNodeId":"src","references":["src"]}}`)}
	for order, ops := range map[string][]Operation{
		"source-first":   {removeSrc, removeConsumer},
		"consumer-first": {removeConsumer, removeSrc},
	} {
		payload := build()
		if err := ApplyOperations(payload, ops); err != nil {
			t.Fatalf("%s: batch delete should succeed: %v", order, err)
		}
		if string(payload["nodes"]) != "[]" || string(payload["connections"]) != "[]" {
			t.Fatalf("%s: unexpected remaining payload nodes=%s connections=%s", order, payload["nodes"], payload["connections"])
		}
	}
	single := build()
	err := ApplyOperations(single, []Operation{removeSrc})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("single delete referenced node must be rejected, got %v", err)
	}
}

// TestApplyOperationsBatchSecurityBoundaries 验证批操作的三类安全边界：
// 1) 同批次 [patch_node(unlock), patch_node(edit)] 与 [patch_node(unlock), remove_node] 均被拒绝；
// 2) 同批次 [remove_node(src), create_node/patch_node(ref->src)] 拒绝留下悬空引用；
// 3) 整块替换 Patch["metadata"] 注入非法非布尔 locked 值返回 400。
func TestApplyOperationsBatchSecurityBoundaries(t *testing.T) {
	var appErr *kernel.AppError

	// 1a. 同批次解锁后编辑必须拒绝。
	unlockThenEdit := map[string]json.RawMessage{
		"nodes":       json.RawMessage(`[{"id":"n1","type":"image","metadata":{"locked":true,"content":"old"}}]`),
		"connections": json.RawMessage(`[]`),
	}
	err := ApplyOperations(unlockThenEdit, []Operation{
		{
			Type: "patch_node", ID: "n1",
			Patch:  map[string]json.RawMessage{"metadata.locked": json.RawMessage(`false`)},
			Before: map[string]json.RawMessage{"metadata.locked": json.RawMessage(`true`)},
		},
		{
			Type: "patch_node", ID: "n1",
			Patch:  map[string]json.RawMessage{"metadata.content": json.RawMessage(`"hacked"`)},
			Before: map[string]json.RawMessage{"metadata.content": json.RawMessage(`"old"`)},
		},
	})
	if !errors.As(err, &appErr) || appErr.Status != 409 || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("same-batch unlock+edit must be rejected with 409, got %v", err)
	}

	// 1b. 同批次解锁后删除必须拒绝。
	unlockThenRemove := map[string]json.RawMessage{
		"nodes":       json.RawMessage(`[{"id":"n1","type":"image","metadata":{"locked":true,"content":"old"}}]`),
		"connections": json.RawMessage(`[]`),
	}
	err = ApplyOperations(unlockThenRemove, []Operation{
		{
			Type: "patch_node", ID: "n1",
			Patch:  map[string]json.RawMessage{"metadata.locked": json.RawMessage(`false`)},
			Before: map[string]json.RawMessage{"metadata.locked": json.RawMessage(`true`)},
		},
		{
			Type: "remove_node", ID: "n1",
			Expected: json.RawMessage(`{"id":"n1","type":"image","metadata":{"locked":false,"content":"old"}}`),
		},
	})
	if !errors.As(err, &appErr) || appErr.Status != 409 || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("same-batch unlock+remove must be rejected with 409, got %v", err)
	}

	// 2a. [remove_node(src), create_node(ref->src)] 拒绝引入对已删节点的悬空引用。
	removeThenCreateRef := map[string]json.RawMessage{
		"nodes":       json.RawMessage(`[{"id":"src","type":"image","metadata":{"content":"a"}}]`),
		"connections": json.RawMessage(`[]`),
	}
	err = ApplyOperations(removeThenCreateRef, []Operation{
		{
			Type: "remove_node", ID: "src",
			Expected: json.RawMessage(`{"id":"src","type":"image","metadata":{"content":"a"}}`),
		},
		{
			Type: "create_node",
			Node: json.RawMessage(`{"id":"dst","type":"video","metadata":{"firstFrameNodeId":"src"}}`),
		},
	})
	if !errors.As(err, &appErr) || appErr.Status != 409 || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("remove_node followed by create_node referencing deleted node must be rejected with 409, got %v", err)
	}

	// 2b. [remove_node(src), patch_node(ref->src)] 同样拒绝留下悬空引用。
	removeThenPatchRef := map[string]json.RawMessage{
		"nodes":       json.RawMessage(`[{"id":"src","type":"image","metadata":{"content":"a"}},{"id":"dst","type":"video","metadata":{}}]`),
		"connections": json.RawMessage(`[]`),
	}
	err = ApplyOperations(removeThenPatchRef, []Operation{
		{
			Type: "remove_node", ID: "src",
			Expected: json.RawMessage(`{"id":"src","type":"image","metadata":{"content":"a"}}`),
		},
		{
			Type: "patch_node", ID: "dst",
			Patch:  map[string]json.RawMessage{"metadata.firstFrameNodeId": json.RawMessage(`"src"`)},
			Before: map[string]json.RawMessage{"metadata.firstFrameNodeId": json.RawMessage(`null`)},
		},
	})
	if !errors.As(err, &appErr) || appErr.Status != 409 || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("remove_node followed by patch_node referencing deleted node must be rejected with 409, got %v", err)
	}

	// 3. 整块替换 Patch["metadata"] 注入非布尔 locked 必须返回 400。
	for _, rawMeta := range []string{
		`{"locked":"false","content":"x"}`,
		`{"locked":1,"content":"x"}`,
		`{"locked":null,"content":"x"}`,
	} {
		wholeMeta := map[string]json.RawMessage{
			"nodes":       json.RawMessage(`[{"id":"n1","type":"image","metadata":{"content":"old"}}]`),
			"connections": json.RawMessage(`[]`),
		}
		err = ApplyOperations(wholeMeta, []Operation{{
			Type: "patch_node", ID: "n1",
			Patch:  map[string]json.RawMessage{"metadata": json.RawMessage(rawMeta)},
			Before: map[string]json.RawMessage{"metadata": json.RawMessage(`{"content":"old"}`)},
		}})
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("whole metadata replacement with invalid locked %s must return 400, got %v", rawMeta, err)
		}
	}
}

// TestApplyOperationsConnectionStyleValidation 验证 A4 connectionStyle 顶层一等字段契约：
// 1) set_field 允许 "bezier" / "step" / "straight" / null（及 optionalOperationField 缺省处理）；
// 2) 非法枚举值（空串、未知字符串、含空白、数字、布尔、对象、数组）一律返回 400 invalid_argument；
// 3) DiffDocuments 自动为 connectionStyle 变更生成 set_field，并发基线不一致返回 409。
func TestApplyOperationsConnectionStyleValidation(t *testing.T) {
	payload := map[string]json.RawMessage{
		"id":          json.RawMessage(`"canvas-conn-style"`),
		"nodes":       json.RawMessage(`[]`),
		"connections": json.RawMessage(`[]`),
	}

	// 缺省 BeforeValue 写入 "bezier"，依次切换为 "step" -> "straight"，再以 null / 缺省 Value 清空。
	steps := []struct {
		op   Operation
		want string
	}{
		{
			op:   Operation{Type: "set_field", Field: "connectionStyle", Value: json.RawMessage(`"bezier"`)},
			want: `"bezier"`,
		},
		{
			op:   Operation{Type: "set_field", Field: "connectionStyle", Value: json.RawMessage(`"step"`), BeforeValue: json.RawMessage(`"bezier"`)},
			want: `"step"`,
		},
		{
			op:   Operation{Type: "set_field", Field: "connectionStyle", Value: json.RawMessage(`"straight"`), BeforeValue: json.RawMessage(`"step"`)},
			want: `"straight"`,
		},
		{
			op:   Operation{Type: "set_field", Field: "connectionStyle", Value: json.RawMessage(`null`), BeforeValue: json.RawMessage(`"straight"`)},
			want: "",
		},
		{
			op:   Operation{Type: "set_field", Field: "connectionStyle", Value: json.RawMessage(`"step"`), BeforeValue: json.RawMessage(`null`)},
			want: `"step"`,
		},
		{
			op:   Operation{Type: "set_field", Field: "connectionStyle", BeforeValue: json.RawMessage(`"step"`)},
			want: "",
		},
	}
	for i, step := range steps {
		if err := ApplyOperations(payload, []Operation{step.op}); err != nil {
			t.Fatalf("step %d failed: %v", i, err)
		}
		got, exists := payload["connectionStyle"]
		if step.want == "" {
			if exists {
				t.Fatalf("step %d expected connectionStyle deleted, got %s", i, got)
			}
		} else if !exists || string(got) != step.want {
			t.Fatalf("step %d connectionStyle = %q (exists=%v), want %s", i, string(got), exists, step.want)
		}
	}

	// 非法值一律返回 400 invalid_argument。
	invalidValues := []string{`""`, `"curved"`, `" bezier "`, `"STEP"`, `123`, `true`, `{}`, `[]`}
	var appErr *kernel.AppError
	for _, raw := range invalidValues {
		err := ApplyOperations(payload, []Operation{{
			Type:        "set_field",
			Field:       "connectionStyle",
			Value:       json.RawMessage(raw),
			BeforeValue: json.RawMessage(`null`),
		}})
		if !errors.As(err, &appErr) || appErr.Status != 400 || appErr.Reason != kernel.ReasonInvalidArgument {
			t.Fatalf("invalid connectionStyle %s: want 400 invalid_argument, got %v", raw, err)
		}
	}

	// 基线不一致返回 409 字段冲突。
	payload["connectionStyle"] = json.RawMessage(`"bezier"`)
	err := ApplyOperations(payload, []Operation{{
		Type:        "set_field",
		Field:       "connectionStyle",
		Value:       json.RawMessage(`"straight"`),
		BeforeValue: json.RawMessage(`"step"`),
	}})
	if !errors.As(err, &appErr) || appErr.Status != 409 || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("stale connectionStyle baseline: want 409 canvas_field_conflict, got %v", err)
	}

	// DiffDocuments 自动识别 connectionStyle 变更。
	ops := DiffDocuments(
		map[string]any{"nodes": []any{}, "connections": []any{}, "connectionStyle": "bezier"},
		map[string]any{"nodes": []any{}, "connections": []any{}, "connectionStyle": "step"},
	)
	if len(ops) != 1 || ops[0].Type != "set_field" || ops[0].Field != "connectionStyle" || string(ops[0].Value) != `"step"` || string(ops[0].BeforeValue) != `"bezier"` {
		t.Fatalf("unexpected diff ops for connectionStyle: %#v", ops)
	}
}

// TestApplyOperationsSanitizesTransientMetadataPreservingTaskClock 验证瞬态进度无条件写前守卫：
// 1) create_node / patch_node 在任意状态（loading/stopping/success）均无条件剥离 fileUploadProgress 与 progress；
// 2) 严格保留 taskUpdatedAt / taskId / clientTaskId / startedAt / status / generationEffectKeys；
// 3) 老/脏客户端连续发送 fileUploadProgress 或 progress 不触发 409 冲突且落库永久干净。
func TestApplyOperationsSanitizesTransientMetadataPreservingTaskClock(t *testing.T) {
	payload := map[string]json.RawMessage{
		"id":          json.RawMessage(`"canvas-transient"`),
		"nodes":       json.RawMessage(`[]`),
		"connections": json.RawMessage(`[]`),
	}
	loadingNode := json.RawMessage(`{
		"id": "n-loading",
		"type": "image",
		"metadata": {
			"status": "loading",
			"progress": 42,
			"fileUploadProgress": 75,
			"taskId": "task-1",
			"clientTaskId": "client-task-1",
			"startedAt": "2026-01-01T00:00:00Z",
			"taskUpdatedAt": "2026-01-01T00:00:05Z",
			"generationEffectKeys": ["fx-1"]
		}
	}`)
	stoppingNode := json.RawMessage(`{
		"id": "n-stopping",
		"type": "video",
		"metadata": {
			"status": "stopping",
			"progress": 80,
			"fileUploadProgress": 10,
			"taskUpdatedAt": "2026-01-01T00:01:00Z"
		}
	}`)
	successNode := json.RawMessage(`{
		"id": "n-success",
		"type": "image",
		"metadata": {
			"status": "success",
			"progress": 100,
			"fileUploadProgress": 100,
			"taskUpdatedAt": "2026-01-01T00:02:00Z"
		}
	}`)

	if err := ApplyOperations(payload, []Operation{
		{Type: "create_node", Node: loadingNode},
		{Type: "create_node", Node: loadingNode}, // 携带瞬态字段的同节点幂等重放也应通过。
		{Type: "create_node", Node: stoppingNode},
		{Type: "create_node", Node: successNode},
	}); err != nil {
		t.Fatalf("create_node sanitize failed: %v", err)
	}

	readNodeMeta := func(id string) map[string]any {
		t.Helper()
		var nodes []map[string]any
		if err := json.Unmarshal(payload["nodes"], &nodes); err != nil {
			t.Fatal(err)
		}
		for _, node := range nodes {
			if node["id"] == id {
				return node["metadata"].(map[string]any)
			}
		}
		t.Fatalf("node %q not found", id)
		return nil
	}

	loadingMeta := readNodeMeta("n-loading")
	if _, exists := loadingMeta["fileUploadProgress"]; exists {
		t.Fatalf("loading node must strip fileUploadProgress: %#v", loadingMeta)
	}
	if _, exists := loadingMeta["progress"]; exists {
		t.Fatalf("loading node must strip progress: %#v", loadingMeta)
	}
	for k, want := range map[string]string{
		"status":        "loading",
		"taskId":        "task-1",
		"clientTaskId":  "client-task-1",
		"startedAt":     "2026-01-01T00:00:00Z",
		"taskUpdatedAt": "2026-01-01T00:00:05Z",
	} {
		if loadingMeta[k] != want {
			t.Fatalf("loading node must preserve %s=%q, got %#v", k, want, loadingMeta[k])
		}
	}
	if effects, ok := loadingMeta["generationEffectKeys"].([]any); !ok || len(effects) != 1 || effects[0] != "fx-1" {
		t.Fatalf("loading node must preserve generationEffectKeys, got %#v", loadingMeta["generationEffectKeys"])
	}

	stoppingMeta := readNodeMeta("n-stopping")
	if _, exists := stoppingMeta["progress"]; exists {
		t.Fatalf("stopping node must strip progress: %#v", stoppingMeta)
	}
	if _, exists := stoppingMeta["fileUploadProgress"]; exists {
		t.Fatalf("stopping node must strip fileUploadProgress: %#v", stoppingMeta)
	}
	if stoppingMeta["taskUpdatedAt"] != "2026-01-01T00:01:00Z" {
		t.Fatalf("stopping node must preserve taskUpdatedAt: %#v", stoppingMeta)
	}

	successMeta := readNodeMeta("n-success")
	if _, exists := successMeta["fileUploadProgress"]; exists {
		t.Fatalf("success node must strip fileUploadProgress: %#v", successMeta)
	}
	if _, exists := successMeta["progress"]; exists {
		t.Fatalf("success node must unconditionally strip progress: %#v", successMeta)
	}
	if successMeta["taskUpdatedAt"] != "2026-01-01T00:02:00Z" {
		t.Fatalf("success node must preserve taskUpdatedAt: %#v", successMeta)
	}

	// patch_node：老/脏客户端写入 fileUploadProgress 与 progress，均在写前剥离且不阻塞后续写入。
	if err := ApplyOperations(payload, []Operation{{
		Type: "patch_node",
		ID:   "n-loading",
		Patch: map[string]json.RawMessage{
			"metadata.fileUploadProgress": json.RawMessage(`88`),
			"metadata.progress":           json.RawMessage(`65`),
			"metadata.taskUpdatedAt":      json.RawMessage(`"2026-01-01T00:00:10Z"`),
		},
		Before: map[string]json.RawMessage{
			"metadata.fileUploadProgress": json.RawMessage(`75`),
			"metadata.progress":           json.RawMessage(`42`),
			"metadata.taskId":             json.RawMessage(`"task-1"`),
			"metadata.taskUpdatedAt":      json.RawMessage(`"2026-01-01T00:00:05Z"`),
		},
	}}); err != nil {
		t.Fatalf("dirty client patch_node should succeed and sanitize: %v", err)
	}
	loadingMeta = readNodeMeta("n-loading")
	if _, exists := loadingMeta["fileUploadProgress"]; exists {
		t.Fatalf("patch_node must strip fileUploadProgress: %#v", loadingMeta)
	}
	if _, exists := loadingMeta["progress"]; exists {
		t.Fatalf("patch_node loading state must strip progress: %#v", loadingMeta)
	}
	if loadingMeta["taskUpdatedAt"] != "2026-01-01T00:00:10Z" {
		t.Fatalf("patch_node must preserve updated taskUpdatedAt: %#v", loadingMeta)
	}

	// 从 loading 态推进到 success 态时即便旧客户端携带 progress=100 也无条件剥离，同时保留 status 与 taskUpdatedAt。
	if err := ApplyOperations(payload, []Operation{{
		Type: "patch_node",
		ID:   "n-loading",
		Patch: map[string]json.RawMessage{
			"metadata.status":        json.RawMessage(`"success"`),
			"metadata.progress":      json.RawMessage(`100`),
			"metadata.taskUpdatedAt": json.RawMessage(`"2026-01-01T00:00:20Z"`),
		},
		Before: map[string]json.RawMessage{
			"metadata.status":        json.RawMessage(`"loading"`),
			"metadata.progress":      json.RawMessage(`65`),
			"metadata.taskId":        json.RawMessage(`"task-1"`),
			"metadata.taskUpdatedAt": json.RawMessage(`"2026-01-01T00:00:10Z"`),
		},
	}}); err != nil {
		t.Fatalf("loading -> success transition failed: %v", err)
	}
	loadingMeta = readNodeMeta("n-loading")
	if loadingMeta["status"] != "success" || loadingMeta["taskUpdatedAt"] != "2026-01-01T00:00:20Z" {
		t.Fatalf("success state must preserve status/taskUpdatedAt: %#v", loadingMeta)
	}
	if _, exists := loadingMeta["progress"]; exists {
		t.Fatalf("success state must unconditionally strip progress: %#v", loadingMeta)
	}

	// 整块替换 metadata 时同样无条件剥离瞬态字段且保留 taskUpdatedAt。
	if err := ApplyOperations(payload, []Operation{{
		Type: "patch_node",
		ID:   "n-stopping",
		Patch: map[string]json.RawMessage{
			"metadata": json.RawMessage(`{"status":"stopping","progress":95,"fileUploadProgress":50,"taskUpdatedAt":"2026-01-01T00:01:30Z"}`),
		},
		Before: map[string]json.RawMessage{
			"metadata": json.RawMessage(`{"status":"stopping","taskUpdatedAt":"2026-01-01T00:01:00Z"}`),
		},
	}}); err != nil {
		t.Fatalf("whole metadata patch failed: %v", err)
	}
	stoppingMeta = readNodeMeta("n-stopping")
	if _, exists := stoppingMeta["progress"]; exists {
		t.Fatalf("whole metadata replacement in stopping must strip progress: %#v", stoppingMeta)
	}
	if _, exists := stoppingMeta["fileUploadProgress"]; exists {
		t.Fatalf("whole metadata replacement must strip fileUploadProgress: %#v", stoppingMeta)
	}
	if stoppingMeta["taskUpdatedAt"] != "2026-01-01T00:01:30Z" {
		t.Fatalf("whole metadata replacement must keep taskUpdatedAt: %#v", stoppingMeta)
	}
}

// TestApplyOperationsUpdateConnectionReconnectAndConflict 验证 A4 端点拖拽重连所依赖的
// update_connection 原子更新、幂等重放、基线冲突、端点缺失与目标连线不存在处理。
func TestApplyOperationsUpdateConnectionReconnectAndConflict(t *testing.T) {
	payload := map[string]json.RawMessage{
		"id": json.RawMessage(`"canvas-reconnect"`),
		"nodes": json.RawMessage(`[
			{"id":"n1","type":"text"},
			{"id":"n2","type":"image"},
			{"id":"n3","type":"video"}
		]`),
		"connections": json.RawMessage(`[
			{"id":"edge-1","fromNodeId":"n1","toNodeId":"n2","fromHandleId":"right","toHandleId":"left"}
		]`),
	}
	beforeEdge := json.RawMessage(`{"id":"edge-1","fromNodeId":"n1","toNodeId":"n2","fromHandleId":"right","toHandleId":"left"}`)
	reconnectedEdge := json.RawMessage(`{"id":"edge-1","fromNodeId":"n1","toNodeId":"n3","fromHandleId":"right","toHandleId":"left"}`)

	// 1. 端点重连：保留原 edge-1，将终点从 n2 改接到 n3。
	if err := ApplyOperations(payload, []Operation{{
		Type:       "update_connection",
		ID:         "edge-1",
		Connection: reconnectedEdge,
		Expected:   beforeEdge,
	}}); err != nil {
		t.Fatalf("reconnect update_connection failed: %v", err)
	}
	var edges []map[string]any
	if err := json.Unmarshal(payload["connections"], &edges); err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0]["id"] != "edge-1" || edges[0]["toNodeId"] != "n3" {
		t.Fatalf("unexpected reconnected edges: %#v", edges)
	}

	// 2. 幂等重放同一重连操作成功。
	if err := ApplyOperations(payload, []Operation{{
		Type:       "update_connection",
		ID:         "edge-1",
		Connection: reconnectedEdge,
		Expected:   beforeEdge,
	}}); err != nil {
		t.Fatalf("idempotent update_connection replay failed: %v", err)
	}

	// 3. 基线冲突：Expected 仍指向旧 n2，但试图改接到另一目标（改为 n2->n3 以外的 n2->n1）返回 409。
	var appErr *kernel.AppError
	err := ApplyOperations(payload, []Operation{{
		Type:       "update_connection",
		ID:         "edge-1",
		Connection: json.RawMessage(`{"id":"edge-1","fromNodeId":"n2","toNodeId":"n3","fromHandleId":"right","toHandleId":"left"}`),
		Expected:   beforeEdge,
	}})
	if !errors.As(err, &appErr) || appErr.Status != 409 || appErr.Reason != kernel.ReasonCanvasFieldConflict {
		t.Fatalf("stale update_connection expected 409 canvas_field_conflict, got %v", err)
	}

	// 4. 端点节点不存在返回 400。
	err = ApplyOperations(payload, []Operation{{
		Type:       "update_connection",
		ID:         "edge-1",
		Connection: json.RawMessage(`{"id":"edge-1","fromNodeId":"n1","toNodeId":"missing-node"}`),
		Expected:   reconnectedEdge,
	}})
	if !errors.As(err, &appErr) || appErr.Status != 400 {
		t.Fatalf("missing endpoint node expected 400, got %v", err)
	}

	// 5. 目标连线不存在返回 409 canvas_object_missing。
	err = ApplyOperations(payload, []Operation{{
		Type:       "update_connection",
		ID:         "edge-missing",
		Connection: json.RawMessage(`{"id":"edge-missing","fromNodeId":"n1","toNodeId":"n3"}`),
		Expected:   json.RawMessage(`{"id":"edge-missing","fromNodeId":"n1","toNodeId":"n2"}`),
	}})
	if !errors.As(err, &appErr) || appErr.Status != 409 || appErr.Reason != kernel.ReasonCanvasObjectMissing {
		t.Fatalf("missing connection expected 409 canvas_object_missing, got %v", err)
	}
}

// TestVideoDraftRuntimePersistenceVsClonedReset 验证 P0-1 区分语义：
//  1. 普通画布保存（ApplyOperations）仅剥离 fileUploadProgress / progress，
//     完整保留已就绪样片的 videoDraft / videoDraftStage: "draft_ready" / videoDraftSourceTaskId / taskBackend；
//  2. 克隆/回滚/语义撤销复用的 ResetClonedNodeRuntimeState 必须清除 taskBackend 与全部 videoDraft* 键，
//     防止残留 videoDraftStage: "final_generating" / "draft_generating" 永久锁死或无源任务误露升级条。
func TestVideoDraftRuntimePersistenceVsClonedReset(t *testing.T) {
	payload := map[string]json.RawMessage{
		"id":          json.RawMessage(`"canvas-video-draft"`),
		"nodes":       json.RawMessage(`[]`),
		"connections": json.RawMessage(`[]`),
	}
	draftReadyNode := json.RawMessage(`{
		"id": "v-draft-ready",
		"type": "video",
		"metadata": {
			"status": "success",
			"storageKey": "resource:res-draft-1",
			"content": "/api/resources/res-draft-1/file",
			"progress": 100,
			"fileUploadProgress": 100,
			"taskId": "task-draft-1",
			"taskBackend": "account",
			"videoDraft": true,
			"videoDraftStage": "draft_ready",
			"videoDraftSourceTaskId": "task-draft-1",
			"videoDraftResolution": "480p",
			"videoDraftReferenceOnly": true
		}
	}`)
	if err := ApplyOperations(payload, []Operation{{Type: "create_node", Node: draftReadyNode}}); err != nil {
		t.Fatalf("create draft ready node: %v", err)
	}
	var nodes []map[string]any
	if err := json.Unmarshal(payload["nodes"], &nodes); err != nil {
		t.Fatal(err)
	}
	savedMeta := nodes[0]["metadata"].(map[string]any)
	if _, exists := savedMeta["progress"]; exists {
		t.Fatalf("normal save must strip progress: %#v", savedMeta)
	}
	if _, exists := savedMeta["fileUploadProgress"]; exists {
		t.Fatalf("normal save must strip fileUploadProgress: %#v", savedMeta)
	}
	if savedMeta["videoDraft"] != true || savedMeta["videoDraftStage"] != "draft_ready" ||
		savedMeta["videoDraftSourceTaskId"] != "task-draft-1" || savedMeta["videoDraftResolution"] != "480p" ||
		savedMeta["videoDraftReferenceOnly"] != true || savedMeta["taskBackend"] != "account" {
		t.Fatalf("normal save must preserve draft_ready upgrade bindings, got %#v", savedMeta)
	}

	// 复制/回滚/语义撤销场景：即使节点处于 final_generating 或 draft_generating，复位后均不得残留任何 videoDraft* / taskBackend。
	for _, tc := range []struct {
		name       string
		meta       map[string]any
		wantStatus string
	}{
		{
			name: "final_generating_with_media",
			meta: map[string]any{
				"status":                  "loading",
				"storageKey":              "resource:res-draft-1",
				"content":                 "/api/resources/res-draft-1/file",
				"prompt":                  "保留提示词",
				"taskId":                  "task-final-1",
				"taskBackend":             "account",
				"videoDraft":              true,
				"videoDraftStage":         "final_generating",
				"videoDraftSourceTaskId":  "task-draft-1",
				"videoDraftResolution":    "1080p",
				"videoDraftError":         "上次超时",
				"videoDraftReferenceOnly": true,
			},
			wantStatus: "success",
		},
		{
			name: "draft_generating_without_media",
			meta: map[string]any{
				"status":                 "loading",
				"prompt":                 "保留提示词",
				"taskId":                 "task-draft-2",
				"taskBackend":            "workflow",
				"videoDraft":             true,
				"videoDraftStage":        "draft_generating",
				"videoDraftSourceTaskId": "task-draft-2",
				"videoDraftError":        "排队失败",
			},
			wantStatus: "idle",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ResetClonedNodeRuntimeState(tc.meta)
			if tc.meta["status"] != tc.wantStatus {
				t.Fatalf("status = %v, want %s", tc.meta["status"], tc.wantStatus)
			}
			if tc.meta["prompt"] != "保留提示词" {
				t.Fatalf("prompt should be preserved, got %#v", tc.meta)
			}
			for _, cleared := range []string{
				"taskId", "taskBackend", "videoDraft", "videoDraftStage",
				"videoDraftSourceTaskId", "videoDraftResolution", "videoDraftError", "videoDraftReferenceOnly",
			} {
				if _, exists := tc.meta[cleared]; exists {
					t.Fatalf("ResetClonedNodeRuntimeState must clear %q, meta=%#v", cleared, tc.meta)
				}
			}
		})
	}
}
