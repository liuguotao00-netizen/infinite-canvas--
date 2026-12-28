package document

import (
	"encoding/json"
	"errors"
	"testing"

	"mfncanvas/internal/platform/kernel"
)

func TestApplyOperationsCapabilityValidation(t *testing.T) {
	base := func() map[string]json.RawMessage {
		return map[string]json.RawMessage{
			"id": json.RawMessage(`"c-cap"`),
			"nodes": json.RawMessage(`[
				{"id":"n-img","type":"image","position":{"x":0,"y":0},"width":420,"height":236},
				{"id":"n-pano","type":"panorama","position":{"x":100,"y":0},"width":340,"height":170},
				{"id":"n-txt","type":"text","position":{"x":200,"y":0}},
				{"id":"n-cfg-1","type":"config"},
				{"id":"n-cfg-2","type":"config"},
				{"id":"n-vid","type":"video"},
				{"id":"n-aud","type":"audio"},
				{"id":"n-dir","type":"director"},
				{"id":"n-grp","type":"group"}
			]`),
			"connections": json.RawMessage(`[]`),
		}
	}

	var appErr *kernel.AppError

	// 1. create_node 拒绝未知节点类型与变体名 character。
	for _, badType := range []string{`""`, `"note"`, `"character"`, `"script"`, `"file"`} {
		err := ApplyOperations(base(), []Operation{{
			Type: "create_node",
			Node: json.RawMessage(`{"id":"n-bad","type":` + badType + `}`),
		}})
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("create_node bad type %s must return 400, got %v", badType, err)
		}
	}

	// 2. create_node 拒绝超 ±1e6 坐标与非正宽高。
	for _, rawNode := range []string{
		`{"id":"n-o1","type":"image","position":{"x":1000001,"y":0}}`,
		`{"id":"n-o2","type":"image","position":{"x":0,"y":-1000001}}`,
		`{"id":"n-o3","type":"image","width":0}`,
		`{"id":"n-o4","type":"image","height":-10}`,
		`{"id":"n-o5","type":"image","width":2000000}`,
	} {
		err := ApplyOperations(base(), []Operation{{Type: "create_node", Node: json.RawMessage(rawNode)}})
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("create_node bad geometry %s must return 400, got %v", rawNode, err)
		}
	}

	// 3. patch_node 拒绝原型污染路径与几何越界。
	for _, op := range []Operation{
		{
			Type:   "patch_node",
			ID:     "n-img",
			Patch:  map[string]json.RawMessage{"__proto__.x": json.RawMessage(`1`)},
			Before: map[string]json.RawMessage{"__proto__.x": json.RawMessage(`null`)},
		},
		{
			Type:   "patch_node",
			ID:     "n-img",
			Patch:  map[string]json.RawMessage{"position.x": json.RawMessage(`1500000`)},
			Before: map[string]json.RawMessage{"position.x": json.RawMessage(`0`)},
		},
		{
			Type:   "patch_node",
			ID:     "n-img",
			Patch:  map[string]json.RawMessage{"width": json.RawMessage(`0`)},
			Before: map[string]json.RawMessage{"width": json.RawMessage(`420`)},
		},
	} {
		err := ApplyOperations(base(), []Operation{op})
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("patch_node %+v must return 400, got %v", op, err)
		}
	}

	// 4. create_connection 拦截自环、group 禁连、config↔config、director 连非图、image 拒 video/audio。
	invalidEdges := []string{
		`{"id":"e1","fromNodeId":"n-img","toNodeId":"n-img"}`,
		`{"id":"e2","fromNodeId":"n-grp","toNodeId":"n-img"}`,
		`{"id":"e3","fromNodeId":"n-img","toNodeId":"n-grp"}`,
		`{"id":"e4","fromNodeId":"n-cfg-1","toNodeId":"n-cfg-2"}`,
		`{"id":"e5","fromNodeId":"n-dir","toNodeId":"n-txt"}`,
		`{"id":"e6","fromNodeId":"n-txt","toNodeId":"n-dir"}`,
		`{"id":"e7","fromNodeId":"n-vid","toNodeId":"n-img"}`,
		`{"id":"e8","fromNodeId":"n-aud","toNodeId":"n-pano"}`,
		`{"id":"e9","fromNodeId":"n-aud","toNodeId":"n-txt"}`,
		`{"id":"e10","fromNodeId":"n-vid","toNodeId":"n-aud"}`,
	}
	for _, rawEdge := range invalidEdges {
		err := ApplyOperations(base(), []Operation{{Type: "create_connection", Connection: json.RawMessage(rawEdge)}})
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("create_connection %s must return 400, got %v", rawEdge, err)
		}
	}

	// 5. 合法连线（director <-> panorama、text -> image、audio -> video）放行并通过 ApplyOperationsParsed 返回解析态。
	p := base()
	state, err := ApplyOperationsParsed(p, []Operation{
		{Type: "create_connection", Connection: json.RawMessage(`{"id":"ok-1","fromNodeId":"n-dir","toNodeId":"n-pano"}`)},
		{Type: "create_connection", Connection: json.RawMessage(`{"id":"ok-2","fromNodeId":"n-img","toNodeId":"n-dir"}`)},
		{Type: "create_connection", Connection: json.RawMessage(`{"id":"ok-3","fromNodeId":"n-aud","toNodeId":"n-vid"}`)},
	})
	if err != nil {
		t.Fatalf("valid connections failed: %v", err)
	}
	if len(state.Connections) != 3 || len(state.Nodes) != 9 {
		t.Fatalf("unexpected parsed state: nodes=%d connections=%d", len(state.Nodes), len(state.Connections))
	}
}

func TestExtractCanvasProjectSummaryUpToFourThumbnails(t *testing.T) {
	nodes := []map[string]any{
		{"id": "t1", "type": "text", "metadata": map[string]any{"content": "ignore"}},
		{"id": "i1", "type": "image", "metadata": map[string]any{"storageKey": "resource:r1"}},
		{"id": "i2", "type": "image", "metadata": map[string]any{"storageKey": "resource:r1"}}, // 重复跳过
		{"id": "v1", "type": "video", "metadata": map[string]any{"previewContent": "resource:r2"}},
		{"id": "p1", "type": "panorama", "metadata": map[string]any{"content": "/api/resources/r3/file"}},
		{"id": "i3", "type": "image", "metadata": map[string]any{"storageKey": "data:image/png;base64,abc", "content": "resource:r4"}},
		{"id": "i4", "type": "image", "metadata": map[string]any{"storageKey": "resource:r5"}},
	}
	summary := ExtractCanvasProjectSummaryFromNodes("  多图封面画布  ", nodes)
	if summary.Title != "多图封面画布" || summary.NodeCount != len(nodes) {
		t.Fatalf("unexpected summary header: %+v", summary)
	}
	if summary.ThumbnailURL != "resource:r1" {
		t.Fatalf("ThumbnailURL = %q, want resource:r1", summary.ThumbnailURL)
	}
	if len(summary.PreviewThumbnails) != 4 || summary.PreviewThumbnailsJSON != `["resource:r1","resource:r2","/api/resources/r3/file","resource:r4"]` {
		t.Fatalf("unexpected preview thumbnails: %+v", summary)
	}
}
