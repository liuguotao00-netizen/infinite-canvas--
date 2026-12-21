package service

import (
	"mfncanvas/internal/modules/canvas/document"

	"testing"
)

func TestDiffCanvasDocumentsLeafPatch(t *testing.T) {
	before := map[string]any{
		"title":       "A",
		"nodes":       []any{map[string]any{"id": "n1", "type": "text", "metadata": map[string]any{"content": "old", "prompt": "p"}}},
		"connections": []any{},
	}
	after := map[string]any{
		"title":       "B",
		"nodes":       []any{map[string]any{"id": "n1", "type": "text", "metadata": map[string]any{"content": "new", "prompt": "p"}}},
		"connections": []any{},
	}
	ops := document.DiffDocuments(before, after)
	if len(ops) != 2 {
		t.Fatalf("ops = %#v", ops)
	}
	if ops[0].Type != "patch_node" || ops[0].Patch["metadata.content"] == nil || ops[0].Before["metadata.content"] == nil {
		t.Fatalf("leaf patch = %#v", ops[0])
	}
	if ops[1].Type != "set_field" || ops[1].Field != "title" {
		t.Fatalf("set_field = %#v", ops[1])
	}
}
