package service

import "testing"

func TestUndoPreservesTitleAndRejectsMoves(t *testing.T) {
	pos := map[string]any{"x": 3, "y": 4}
	nodes := []map[string]any{{"id": "n", "title": "新标题", "position": pos}}
	ops := []map[string]any{{"id": "n", "type": "patch_node", "patch": map[string]any{"position.x": 3, "position.y": 4}, "before": map[string]any{"position.x": 1, "position.y": 2}}}
	undo, e := ReverseCanvas(ops, nodes, nil)
	if e != nil || len(undo) != 1 || undo[0]["patch"].(map[string]any)["position.x"] != 1 || undo[0]["patch"].(map[string]any)["title"] != nil {
		t.Fatal(undo, e)
	}
	pos["x"] = 9
	if _, e := ReverseCanvas(ops, nodes, nil); e == nil {
		t.Fatal("覆盖用户移动")
	}
}
