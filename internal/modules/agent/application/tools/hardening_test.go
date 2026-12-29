package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
)

type failingCanvas struct {
	err error
}

func (f *failingCanvas) GetProject(context.Context, string, string) (agentdto.CanvasProjectSnapshot, error) {
	return agentdto.CanvasProjectSnapshot{}, f.err
}
func (f *failingCanvas) ApplyOperations(context.Context, string, string, string, int64, []map[string]any) (agentdto.CanvasApplyResult, error) {
	return agentdto.CanvasApplyResult{}, f.err
}
func (f *failingCanvas) ApplyOperationsWithSnapshot(context.Context, string, string, string, int64, []map[string]any) (agentdto.CanvasSemanticSnapshotResult, error) {
	return agentdto.CanvasSemanticSnapshotResult{}, f.err
}
func (f *failingCanvas) UndoSemanticSnapshot(context.Context, string, string, string, string, string, func(unit any) error) (agentdto.CanvasSemanticUndoResult, error) {
	return agentdto.CanvasSemanticUndoResult{}, f.err
}
func (f *failingCanvas) RenameProject(context.Context, string, string, string) error { return f.err }

type errCatalog struct {
	stubToolsCatalog
	genErr error
}

func (e *errCatalog) GenerationConfig(context.Context, string, agentdto.ModelSelection) (map[string]any, error) {
	return nil, e.genErr
}

func TestBatchValidationDisabledAndBounds(t *testing.T) {
	canvas := &stubToolsCanvas{project: agentdto.CanvasProjectSnapshot{ID: "p1", Revision: 1}}
	reg := NewRegistry(canvas, &stubToolsCatalog{}, nil, stubToolsMedia{}, nil, nil, nil)
	ec := &ExecContext{
		Ctx:           context.Background(),
		UserID:        "u1",
		ProjectID:     "p1",
		DisabledTools: map[string]bool{"delete_node": true},
	}

	// 1) len == 0 -> too_few_items
	res, _, err := reg.executeCanvasBatch(context.Background(), ec, map[string]any{"actions": []any{}})
	if err != nil || res["issue"] != "too_few_items" {
		t.Fatalf("expected too_few_items, got res=%+v err=%v", res, err)
	}

	// 2) len > 12 -> too_many_items
	tooMany := make([]any, 13)
	for i := range tooMany {
		tooMany[i] = map[string]any{"tool": "create_text_node", "arguments": map[string]any{"text": "x"}}
	}
	res, _, err = reg.executeCanvasBatch(context.Background(), ec, map[string]any{"actions": tooMany})
	if err != nil || res["issue"] != "too_many_items" {
		t.Fatalf("expected too_many_items, got res=%+v err=%v", res, err)
	}

	// 3) DisabledTools 预扫拦截
	res, _, err = reg.executeCanvasBatch(context.Background(), ec, map[string]any{
		"actions": []any{
			map[string]any{"tool": "delete_node", "arguments": map[string]any{"nodeId": "n1"}},
		},
	})
	if err != nil || res["code"] != "tool_disabled" || res["childTool"] != "delete_node" {
		t.Fatalf("expected tool_disabled for delete_node, got res=%+v err=%v", res, err)
	}
}

func TestValidateSchemaValueExtendedTypes(t *testing.T) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"tags":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": float64(1)},
			"score": map[string]any{"type": "number", "minimum": float64(0), "maximum": float64(10)},
			"count": map[string]any{"type": "integer", "minimum": float64(1)},
		},
		"required": []any{"tags", "score", "count"},
	}
	var issues []ValidationIssue
	validateSchemaValue(schema, map[string]any{
		"tags":  []string{"a", "b"},
		"score": float32(7.5),
		"count": json.Number("3"),
	}, "", &issues)
	if len(issues) != 0 {
		t.Fatalf("expected no validation issues for []string/float32/json.Number, got %+v", issues)
	}

	var badIssues []ValidationIssue
	validateSchemaValue(schema, map[string]any{
		"tags":  []string{},
		"score": float32(15.0),
		"count": json.Number("0"),
	}, "", &badIssues)
	if len(badIssues) != 3 {
		t.Fatalf("expected 3 validation issues for out-of-range []string/float32/json.Number, got %+v", badIssues)
	}
}

func TestQueryGetProjectErrorClassificationAndGenerationConfigFailure(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		wantClass string
		wantCode  string
	}{
		{"timeout", context.DeadlineExceeded, "timeout", "timeout"},
		{"forbidden", kernel.Forbidden("denied"), "permission_violation", "canvas_forbidden"},
		{"server 500", &kernel.AppError{Status: http.StatusInternalServerError, Reason: "internal", Message: "db down"}, "upstream_failure", "canvas_unavailable"},
		{"not found", kernel.NotFound("missing"), "state_conflict", "canvas_not_found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg := NewRegistry(&failingCanvas{err: tc.err}, &stubToolsCatalog{}, nil, stubToolsMedia{}, nil, nil, nil)
			res, _, err := reg.executeQuery(context.Background(), &ExecContext{
				Ctx: context.Background(), UserID: "u1", ProjectID: "p1",
			}, "get_canvas_summary", map[string]any{})
			if err != nil || res["errorClass"] != tc.wantClass || res["code"] != tc.wantCode {
				t.Fatalf("got res=%+v err=%v, want class=%s code=%s", res, err, tc.wantClass, tc.wantCode)
			}
		})
	}

	reg := NewRegistry(&stubToolsCanvas{project: agentdto.CanvasProjectSnapshot{ID: "p1"}}, &errCatalog{genErr: errors.New("upstream fail")}, nil, stubToolsMedia{}, nil, nil, nil)
	res, _, err := reg.executeQuery(context.Background(), &ExecContext{
		Ctx: context.Background(), UserID: "u1", ProjectID: "p1",
	}, "get_generation_config", map[string]any{})
	if err != nil || res["ok"] != false || res["code"] != "generation_config_failed" {
		t.Fatalf("expected ok=false on GenerationConfig failure, got res=%+v err=%v", res, err)
	}
}

func TestMediaReadOnlyReuseOnlyEditImageValidationAndNoDataURL(t *testing.T) {
	canvas := &stubToolsCanvas{
		project: agentdto.CanvasProjectSnapshot{
			ID: "p1", Revision: 5,
			Nodes: []map[string]any{
				{
					"id": "img-done", "type": "image", "title": "已完成图",
					"metadata": map[string]any{"status": "success", "content": "/api/resources/r1/file"},
				},
				{
					"id": "img-empty", "type": "image", "title": "空图",
					"metadata": map[string]any{"status": "idle", "content": "data:image/png;base64,AAAA"},
				},
			},
		},
	}
	reg := NewRegistry(canvas, &stubToolsCatalog{}, nil, stubToolsMedia{}, nil, nil, nil)

	// 1) ReadOnlyReuseOnly 命中 success 节点正常复用
	res, _, err := reg.executeMedia(&ExecContext{
		Ctx: context.Background(), UserID: "u1", ProjectID: "p1", ReadOnlyReuseOnly: true,
	}, "generate_image", map[string]any{"nodeId": "img-done", "prompt": "p", "sourceNodeIds": []any{}})
	if err != nil || res["ok"] != true || res["reused"] != true {
		t.Fatalf("expected reuse hit in ReadOnlyReuseOnly mode, got res=%+v err=%v", res, err)
	}

	// 2) ReadOnlyReuseOnly 未命中复用返回冲突不落盘
	res, _, err = reg.executeMedia(&ExecContext{
		Ctx: context.Background(), UserID: "u1", ProjectID: "p1", ReadOnlyReuseOnly: true,
	}, "generate_image", map[string]any{"prompt": "p", "sourceNodeIds": []any{}})
	if err != nil || res["ok"] != false || res["code"] != "state_conflict" {
		t.Fatalf("expected state_conflict on ReadOnlyReuseOnly miss, got res=%+v err=%v", res, err)
	}
	if len(canvas.applies) != 0 {
		t.Fatalf("expected zero canvas writes in ReadOnlyReuseOnly mode, got %d", len(canvas.applies))
	}

	// 3) edit_image 来源图片无有效 storageKey/URL 被拒绝
	res, _, err = reg.executeMedia(&ExecContext{
		Ctx: context.Background(), UserID: "u1", ProjectID: "p1",
	}, "edit_image", map[string]any{"prompt": "修图", "sourceNodeIds": []any{"img-empty"}})
	if err != nil || res["ok"] != false || res["code"] != "invalid_arguments" {
		t.Fatalf("expected invalid_arguments for edit_image without valid source ref, got res=%+v err=%v", res, err)
	}

	// 4) copyMediaItem 禁写 data: base64 到画布节点
	out := map[string]any{}
	copyMediaItem(out, map[string]any{
		"dataUrl":    "data:image/png;base64,iVBORw0KGgo=",
		"storageKey": "resource:res-2",
		"mimeType":   "image/png",
	})
	if _, exists := out["content"]; exists {
		t.Fatalf("data: base64 must not be written to content, got %+v", out)
	}
	if out["storageKey"] != "resource:res-2" {
		t.Fatalf("expected storageKey preserved, got %+v", out)
	}
}
