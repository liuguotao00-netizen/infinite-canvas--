package document

import (
	"encoding/json"
	"errors"
	"testing"

	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/canvascap"
)

func TestApplyOperationsCapabilityValidation(t *testing.T) {
	base := func() map[string]json.RawMessage {
		return map[string]json.RawMessage{
			"id": json.RawMessage(`"c-cap"`),
			"nodes": json.RawMessage(`[
				{"id":"n-img","type":"image","position":{"x":0,"y":0},"width":420,"height":236},
				{"id":"n-pano","type":"panorama","position":{"x":100,"y":0},"width":340,"height":170},
				{"id":"n-txt","type":"text","position":{"x":200,"y":0}},
				{"id":"n-char","type":"character","position":{"x":250,"y":0},"width":280,"height":360},
				{"id":"n-prod","type":"product","position":{"x":300,"y":0},"width":280,"height":360},
				{"id":"n-cfg-1","type":"config"},
				{"id":"n-cfg-2","type":"config"},
				{"id":"n-vid","type":"video"},
				{"id":"n-aud","type":"audio"},
				{"id":"n-cg","type":"colorgrade"},
				{"id":"n-mc","type":"media-conversion"},
				{"id":"n-dir","type":"director"},
				{"id":"n-grp","type":"group"}
			]`),
			"connections": json.RawMessage(`[]`),
		}
	}

	var appErr *kernel.AppError

	// 1. create_node 拒绝未知节点类型；character 与 product 作为一等基础节点允许创建。
	for _, badType := range []string{`""`, `"unknown_widget"`, `"script"`, `"file"`} {
		err := ApplyOperations(base(), []Operation{{
			Type: "create_node",
			Node: json.RawMessage(`{"id":"n-bad","type":` + badType + `}`),
		}})
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("create_node bad type %s must return 400, got %v", badType, err)
		}
	}
	for _, validCard := range []string{
		`{"id":"n-new-char","type":"character","position":{"x":10,"y":20},"width":280,"height":360}`,
		`{"id":"n-new-prod","type":"product","position":{"x":320,"y":20},"width":280,"height":360}`,
	} {
		if err := ApplyOperations(base(), []Operation{{Type: "create_node", Node: json.RawMessage(validCard)}}); err != nil {
			t.Fatalf("create_node valid card %s failed: %v", validCard, err)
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

	// 3. patch_node 拒绝原型污染路径与几何越界；character/product 能力描述器禁止低级 patch 修改 metadata.content。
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
	reg := canvascap.BuiltinRegistry()
	for _, cardType := range []string{"character", "product"} {
		desc, ok := reg.Resolve(cardType)
		if !ok || desc.Type != cardType {
			t.Fatalf("canvascap %q must be a first-class base node: ok=%v desc=%+v", cardType, ok, desc)
		}
		if err := desc.ValidatePatch(map[string]any{"metadata.content": "illegal-overwrite"}); err == nil {
			t.Fatalf("%q node must reject low-level metadata.content patch", cardType)
		}
		if err := desc.ValidatePatch(map[string]any{"title": "新标题", "position.x": 64.0}); err != nil {
			t.Fatalf("%q node should allow title/position patch: %v", cardType, err)
		}
	}

	// 4. create_connection 拦截自环、group 禁连、character/product 禁止作为连线目标、config↔config、director 约束与媒体拒入矩阵。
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
		`{"id":"e11","fromNodeId":"n-img","toNodeId":"n-char"}`,
		`{"id":"e12","fromNodeId":"n-txt","toNodeId":"n-char"}`,
		`{"id":"e13","fromNodeId":"n-prod","toNodeId":"n-char"}`,
		`{"id":"e14","fromNodeId":"n-img","toNodeId":"n-prod"}`,
		`{"id":"e15","fromNodeId":"n-txt","toNodeId":"n-prod"}`,
		`{"id":"e16","fromNodeId":"n-char","toNodeId":"n-prod"}`,
		`{"id":"e17","fromNodeId":"n-dir","toNodeId":"n-char"}`,
		`{"id":"e18","fromNodeId":"n-dir","toNodeId":"n-prod"}`,
		`{"id":"e19","fromNodeId":"n-prod","toNodeId":"n-aud"}`,
	}
	for _, rawEdge := range invalidEdges {
		err := ApplyOperations(base(), []Operation{{Type: "create_connection", Connection: json.RawMessage(rawEdge)}})
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("create_connection %s must return 400, got %v", rawEdge, err)
		}
	}

	// 5. 合法连线（含 character/product 作为源连入下游视觉、导演台、视频与角色连入音频）放行并通过 ApplyOperationsParsed 返回解析态。
	p := base()
	state, err := ApplyOperationsParsed(p, []Operation{
		{Type: "create_connection", Connection: json.RawMessage(`{"id":"ok-1","fromNodeId":"n-dir","toNodeId":"n-pano"}`)},
		{Type: "create_connection", Connection: json.RawMessage(`{"id":"ok-2","fromNodeId":"n-img","toNodeId":"n-dir"}`)},
		{Type: "create_connection", Connection: json.RawMessage(`{"id":"ok-3","fromNodeId":"n-aud","toNodeId":"n-vid"}`)},
		{Type: "create_connection", Connection: json.RawMessage(`{"id":"ok-4","fromNodeId":"n-char","toNodeId":"n-img"}`)},
		{Type: "create_connection", Connection: json.RawMessage(`{"id":"ok-5","fromNodeId":"n-char","toNodeId":"n-dir"}`)},
		{Type: "create_connection", Connection: json.RawMessage(`{"id":"ok-6","fromNodeId":"n-char","toNodeId":"n-aud"}`)},
		{Type: "create_connection", Connection: json.RawMessage(`{"id":"ok-7","fromNodeId":"n-prod","toNodeId":"n-img"}`)},
		{Type: "create_connection", Connection: json.RawMessage(`{"id":"ok-8","fromNodeId":"n-prod","toNodeId":"n-dir"}`)},
		{Type: "create_connection", Connection: json.RawMessage(`{"id":"ok-9","fromNodeId":"n-prod","toNodeId":"n-vid"}`)},
	})
	if err != nil {
		t.Fatalf("valid connections failed: %v", err)
	}
	if len(state.Connections) != 9 || len(state.Nodes) != 13 {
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

func TestExtractCanvasProjectSummaryCharacterAndProductCards(t *testing.T) {
	nodes := []map[string]any{
		{
			"id":    "char-1",
			"type":  "character",
			"title": "默认角色标题",
			"metadata": map[string]any{
				"characterCard": map[string]any{
					"name":                   "林晓",
					"role":                   "赛博女主",
					"voiceId":                "v-linxiao",
					"voiceSampleResourceKey": "resource:res-voice-1",
					"selectedOutfitId":       "outfit-2",
					"outfits": []any{
						map[string]any{"id": "outfit-1", "label": "日常常服", "storageKey": "resource:res-outfit-1"},
						map[string]any{"id": "outfit-2", "label": "机甲战衣", "storageKey": "resource:res-outfit-2"},
						map[string]any{"id": "outfit-3", "label": "晚礼服", "storageKey": "resource:res-outfit-3"},
					},
				},
			},
		},
		{
			"id":    "char-empty",
			"type":  "character",
			"title": "未配置角色",
			"metadata": map[string]any{
				"characterCard": map[string]any{
					"outfits": []any{},
				},
			},
		},
		{
			"id":    "prod-1",
			"type":  "product",
			"title": "商品节点1",
			"metadata": map[string]any{
				"productCard": map[string]any{
					"name":           "星云保温杯",
					"visualAnchor":   "磨砂钛灰杯身配橙色硅胶提环",
					"sellingPoints":  []any{"24小时长效保温", "316不锈钢内胆", "  "},
					"activeImageIds": []any{"img-2", "img-1", "img-2", "img-nonexistent"},
					"images": []any{
						map[string]any{"id": "img-1", "angle": "cutout", "storageKey": "resource:res-prod-cutout"},
						map[string]any{"id": "img-2", "angle": "front", "storageKey": "resource:res-prod-front"},
						map[string]any{"id": "img-3", "angle": "detail", "storageKey": "resource:res-prod-detail"},
					},
				},
			},
		},
		{
			"id":    "prod-unconfirmed",
			"type":  "product",
			"title": "草稿商品",
			"metadata": map[string]any{
				"productCard": map[string]any{
					"name":           "便携榨汁杯",
					"priceNote":      "原价199现价69",
					"sellingPoints":  []any{},
					"activeImageIds": []any{},
					"images":         []any{},
				},
			},
		},
	}

	summary := ExtractCanvasProjectSummaryFromNodes("电商短剧项目", nodes)
	if summary.NodeCount != len(nodes) {
		t.Fatalf("NodeCount = %d, want %d", summary.NodeCount, len(nodes))
	}

	// 缩略图顺序：角色卡优先选中服装（res-outfit-2），商品卡优先 activeImageIds 首项（res-prod-front）。
	if summary.ThumbnailURL != "resource:res-outfit-2" ||
		summary.PreviewThumbnailsJSON != `["resource:res-outfit-2","resource:res-prod-front"]` {
		t.Fatalf("unexpected card thumbnails: thumb=%q json=%s", summary.ThumbnailURL, summary.PreviewThumbnailsJSON)
	}

	// 缩略图最多取 4 张，超过后不再追加。
	overflowNodes := []map[string]any{
		{"id": "i1", "type": "image", "metadata": map[string]any{"storageKey": "resource:a1"}},
		{"id": "i2", "type": "image", "metadata": map[string]any{"storageKey": "resource:a2"}},
		{"id": "i3", "type": "image", "metadata": map[string]any{"storageKey": "resource:a3"}},
		{"id": "i4", "type": "image", "metadata": map[string]any{"storageKey": "resource:a4"}},
		nodes[0],
		nodes[2],
	}
	overflowSummary := ExtractCanvasProjectSummaryFromNodes("多图后接卡片", overflowNodes)
	if len(overflowSummary.PreviewThumbnails) != 4 || overflowSummary.NodeCount != 6 {
		t.Fatalf("unexpected overflow summary: %+v", overflowSummary)
	}
}

func TestNoteNodeCapabilitiesAndValidation(t *testing.T) {
	base := func() map[string]json.RawMessage {
		return map[string]json.RawMessage{
			"id": json.RawMessage(`"c-note"`),
			"nodes": json.RawMessage(`[
				{"id":"n-img","type":"image","position":{"x":0,"y":0},"width":420,"height":236},
				{"id":"n-note","type":"note","position":{"x":120,"y":80},"width":260,"height":220,"metadata":{"content":"初稿批注","accentColor":"amber","fontSize":15}},
				{"id":"n-grp","type":"group","position":{"x":400,"y":80},"width":520,"height":360,"metadata":{"groupKind":"frame","accentColor":"blue"}}
			]`),
			"connections": json.RawMessage(`[]`),
		}
	}

	var appErr *kernel.AppError

	// 1. 允许创建 note 一等基础节点。
	if err := ApplyOperations(base(), []Operation{{
		Type: "create_node",
		Node: json.RawMessage(`{"id":"n-note-2","type":"note","position":{"x":20,"y":40},"width":260,"height":220}`),
	}}); err != nil {
		t.Fatalf("create_node note failed: %v", err)
	}

	// 2. 7 种合法 accentColor（amber/green/blue/rose/violet/teal/slate）全部放行，非法色由能力描述器拒绝。
	reg := canvascap.BuiltinRegistry()
	noteDesc, ok := reg.Resolve("note")
	if !ok || noteDesc.Type != "note" {
		t.Fatalf("canvascap note must be registered: ok=%v desc=%+v", ok, noteDesc)
	}
	for _, color := range []string{"amber", "green", "blue", "rose", "violet", "teal", "slate"} {
		if err := noteDesc.ValidatePatch(map[string]any{"metadata.accentColor": color}); err != nil {
			t.Fatalf("note ValidatePatch accentColor %q should succeed, got %v", color, err)
		}
		err := ApplyOperations(base(), []Operation{{
			Type:   "patch_node",
			ID:     "n-note",
			Patch:  map[string]json.RawMessage{"metadata.accentColor": json.RawMessage(`"` + color + `"`)},
			Before: map[string]json.RawMessage{"metadata.accentColor": json.RawMessage(`"amber"`)},
		}})
		if err != nil {
			t.Fatalf("note accentColor %q ApplyOperations should succeed, got %v", color, err)
		}
	}
	if err := noteDesc.ValidatePatch(map[string]any{"metadata.accentColor": "neon-pink"}); err == nil {
		t.Fatal("invalid note accentColor must be rejected by canvascap.ValidatePatch")
	}

	// 3. 4 档字号（13/15/18/22）全部放行，非正数与超限字号由能力描述器拒绝。
	for _, size := range []float64{13, 15, 18, 22} {
		if err := noteDesc.ValidatePatch(map[string]any{"metadata.fontSize": size}); err != nil {
			t.Fatalf("note ValidatePatch fontSize %.0f should succeed, got %v", size, err)
		}
	}
	for _, badSize := range []float64{0, -4, 256} {
		if err := noteDesc.ValidatePatch(map[string]any{"metadata.fontSize": badSize}); err == nil {
			t.Fatalf("invalid note fontSize %.0f must be rejected by canvascap.ValidatePatch", badSize)
		}
	}

	// 4. note 双向禁止连线（既不能作为 source 也不能作为 target）。
	for _, edge := range []string{
		`{"id":"e-note-out","fromNodeId":"n-note","toNodeId":"n-img"}`,
		`{"id":"e-note-in","fromNodeId":"n-img","toNodeId":"n-note"}`,
	} {
		err := ApplyOperations(base(), []Operation{{
			Type:       "create_connection",
			Connection: json.RawMessage(edge),
		}})
		if !errors.As(err, &appErr) || appErr.Status != 400 {
			t.Fatalf("note connection %s must return 400, got %v", edge, err)
		}
	}

	// 5. group.metadata.groupKind 仅允许 frame / stack。
	groupDesc, ok := reg.Resolve("group")
	if !ok || groupDesc.Type != "group" {
		t.Fatalf("canvascap group must be registered: ok=%v", ok)
	}
	for _, kind := range []string{"frame", "stack"} {
		if err := groupDesc.ValidatePatch(map[string]any{"metadata.groupKind": kind}); err != nil {
			t.Fatalf("group ValidatePatch groupKind %q should succeed, got %v", kind, err)
		}
		err := ApplyOperations(base(), []Operation{{
			Type:   "patch_node",
			ID:     "n-grp",
			Patch:  map[string]json.RawMessage{"metadata.groupKind": json.RawMessage(`"` + kind + `"`)},
			Before: map[string]json.RawMessage{"metadata.groupKind": json.RawMessage(`"frame"`)},
		}})
		if err != nil {
			t.Fatalf("group groupKind %q ApplyOperations should succeed, got %v", kind, err)
		}
	}
	if err := groupDesc.ValidatePatch(map[string]any{"metadata.groupKind": "folder"}); err == nil {
		t.Fatal("invalid groupKind must be rejected by canvascap.ValidatePatch")
	}
}
