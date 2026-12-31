package canvascap

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestBuiltinRegistryTypesSizesAndVariants(t *testing.T) {
	reg := BuiltinRegistry()
	wantTypes := []string{"audio", "character", "colorgrade", "config", "director", "group", "image", "media-conversion", "note", "panorama", "product", "text", "video"}
	if got := reg.Types(); !reflect.DeepEqual(got, wantTypes) {
		t.Fatalf("Types() = %v, want %v", got, wantTypes)
	}
	if reg.HasType("file") || reg.HasType("script") {
		t.Fatalf("unsupported type must not be exposed as base type")
	}

	wantSizes := map[string][2]float64{
		"image":            {420, 236},
		"panorama":         {340, 170},
		"text":             {340, 240},
		"character":        {280, 360},
		"product":          {280, 360},
		"config":           {440, 240},
		"video":            {420, 236},
		"audio":            {340, 160},
		"colorgrade":       {320, 340},
		"media-conversion": {340, 320},
		"director":         {360, 320},
		"group":            {760, 480},
		"note":             {260, 220},
	}
	for typ, want := range wantSizes {
		w, h, ok := reg.DefaultSize(typ)
		if !ok || w != want[0] || h != want[1] {
			t.Fatalf("DefaultSize(%q) = (%v, %v, %v), want %v", typ, w, h, ok, want)
		}
	}

	// character 与 product 为一等基础节点：仅允许修改标题与几何布局，禁止低级 patch 覆盖 metadata.content。
	for _, cardType := range []string{"character", "product"} {
		cardDesc, ok := reg.Resolve(cardType)
		if !ok || cardDesc.Type != cardType {
			t.Fatalf("Resolve(%s) = %+v ok=%v", cardType, cardDesc, ok)
		}
		if err := cardDesc.ValidatePatch(map[string]any{"metadata.content": "overwrite"}); err == nil {
			t.Fatalf("%s node must reject metadata.content patch", cardType)
		}
		if err := cardDesc.ValidatePatch(map[string]any{"title": "卡片A", "position.x": 120.0}); err != nil {
			t.Fatalf("%s node should allow title/position patch: %v", cardType, err)
		}
	}

	textDesc, ok := reg.Resolve("text")
	if !ok || textDesc.Type != "text" {
		t.Fatalf("Resolve(text) = %+v ok=%v", textDesc, ok)
	}
	node := map[string]any{"id": "n1", "type": "text", "metadata": map[string]any{"content": "old"}}
	if err := textDesc.ApplyPatch(node, map[string]any{"metadata.content": "new", "position.x": 50, "width": 360.0}); err != nil {
		t.Fatalf("ApplyPatch failed: %v", err)
	}
	if node["metadata"].(map[string]any)["content"] != "new" || node["position"].(map[string]any)["x"] != float64(50) {
		t.Fatalf("ApplyPatch mutated node unexpectedly: %#v", node)
	}

	// 便笺节点支持正文/7色主题色/字号补丁，且完全禁止连线。
	noteDesc, ok := reg.Resolve("note")
	if !ok || noteDesc.Type != "note" || noteDesc.Connection.CanSource || noteDesc.Connection.CanTarget {
		t.Fatalf("Resolve(note) = %+v ok=%v", noteDesc, ok)
	}
	if err := noteDesc.ValidatePatch(map[string]any{"metadata.content": "批注内容", "metadata.accentColor": "amber", "metadata.fontSize": 15.0}); err != nil {
		t.Fatalf("note patch should be accepted: %v", err)
	}
	if err := noteDesc.ValidatePatch(map[string]any{"metadata.accentColor": "neon"}); err == nil {
		t.Fatal("note patch must reject invalid accentColor")
	}

	// group 描述器支持 metadata.groupKind = frame | stack。
	groupDesc, ok := reg.Resolve("group")
	if !ok {
		t.Fatal("missing group descriptor")
	}
	if err := groupDesc.ValidatePatch(map[string]any{"metadata.groupKind": "stack"}); err != nil {
		t.Fatalf("group metadata.groupKind=stack should be accepted: %v", err)
	}
	if err := groupDesc.ValidatePatch(map[string]any{"metadata.groupKind": "unknown"}); err == nil {
		t.Fatal("group metadata.groupKind must reject invalid enum")
	}
}

func TestRegistryConnectionMatrix(t *testing.T) {
	reg := BuiltinRegistry()
	mk := func(id, typ string) map[string]any {
		return map[string]any{"id": id, "type": typ}
	}

	// 自环必拒。
	if err := reg.ValidateConnection(mk("n1", "image"), mk("n1", "image")); err == nil {
		t.Fatal("self-loop must be rejected")
	}

	allowed := [][2]string{
		{"text", "image"},
		{"image", "image"},
		{"panorama", "image"},
		{"config", "image"},
		{"director", "image"},
		{"director", "panorama"},
		{"director", "video"},
		{"image", "director"},
		{"panorama", "director"},
		{"text", "panorama"},
		{"image", "panorama"},
		{"text", "text"},
		{"image", "text"},
		{"video", "text"},
		{"config", "text"},
		{"text", "config"},
		{"image", "config"},
		{"panorama", "config"},
		{"video", "config"},
		{"audio", "config"},
		{"text", "video"},
		{"image", "video"},
		{"panorama", "video"},
		{"video", "video"},
		{"audio", "video"},
		{"config", "video"},
		{"text", "audio"},
		{"image", "audio"},
		{"audio", "audio"},
		{"config", "audio"},
		// 角色卡 / 商品卡作为纯源锚点输出到下游视觉、视频、文本、配置、导演台、调色、预处理（角色卡还可输出至音频）
		{"character", "image"},
		{"character", "panorama"},
		{"character", "video"},
		{"character", "text"},
		{"character", "config"},
		{"character", "director"},
		{"character", "colorgrade"},
		{"character", "media-conversion"},
		{"character", "audio"},
		{"product", "image"},
		{"product", "panorama"},
		{"product", "video"},
		{"product", "text"},
		{"product", "config"},
		{"product", "director"},
		{"product", "colorgrade"},
		{"product", "media-conversion"},
	}
	for _, pair := range allowed {
		if err := reg.ValidateConnection(mk("from", pair[0]), mk("to", pair[1])); err != nil {
			t.Errorf("connection %s -> %s should be allowed, got err=%v", pair[0], pair[1], err)
		}
	}

	rejected := [][2]string{
		// group 双向禁连
		{"group", "image"},
		{"image", "group"},
		{"group", "group"},
		// config 互连禁连
		{"config", "config"},
		// image/panorama 拒绝 video/audio
		{"video", "image"},
		{"audio", "image"},
		{"video", "panorama"},
		{"audio", "panorama"},
		// text 拒绝 audio
		{"audio", "text"},
		// audio 拒绝 video 与 product
		{"video", "audio"},
		{"product", "audio"},
		// character 与 product 为纯源节点，禁止任何入边
		{"image", "character"},
		{"text", "character"},
		{"product", "character"},
		{"image", "product"},
		{"text", "product"},
		{"character", "product"},
		{"director", "character"},
		{"director", "product"},
		// director 作为源仅连 image/panorama/video/colorgrade/media-conversion；作为目标仅接收视觉源与资产卡
		{"director", "text"},
		{"director", "audio"},
		{"director", "config"},
		{"director", "director"},
		{"text", "director"},
		{"video", "director"},
		{"audio", "director"},
		{"config", "director"},
	}
	for _, pair := range rejected {
		if err := reg.ValidateConnection(mk("from", pair[0]), mk("to", pair[1])); err == nil {
			t.Errorf("connection %s -> %s must be rejected", pair[0], pair[1])
		}
	}
	if err := reg.ValidateConnection(mk("from", "director"), mk("to", "text")); err == nil || err.Error() != "导演台仅支持连接到图片或视频节点" {
		t.Fatalf("director -> text err = %v, want 导演台仅支持连接到图片或视频节点", err)
	}
	if err := reg.ValidateConnection(mk("from", "video"), mk("to", "director")); err == nil || err.Error() != "导演台仅接受图片、角色卡或商品卡节点连接" {
		t.Fatalf("video -> director err = %v, want 导演台仅接受图片、角色卡或商品卡节点连接", err)
	}

	// 核对 group 补丁字段 metadata.accentColor 与 metadata.expandedHeight 契约。
	groupDesc, ok := reg.Resolve("group")
	if !ok {
		t.Fatal("group descriptor missing")
	}
	if err := groupDesc.ValidatePatch(map[string]any{"metadata.color": "blue"}); err == nil {
		t.Fatal("deprecated metadata.color patch must be rejected")
	}
	if err := groupDesc.ValidatePatch(map[string]any{"metadata.accentColor": "teal", "metadata.expandedHeight": 520.0}); err != nil {
		t.Fatalf("group metadata.accentColor/expandedHeight patch failed: %v", err)
	}
	if err := groupDesc.ValidatePatch(map[string]any{"metadata.accentColor": "neon-pink"}); err == nil {
		t.Fatal("invalid group metadata.accentColor must be rejected")
	}
	if err := groupDesc.ValidatePatch(map[string]any{"metadata.expandedHeight": 0}); err == nil {
		t.Fatal("non-positive group metadata.expandedHeight must be rejected")
	}
	if err := groupDesc.ValidatePatch(map[string]any{"metadata.expandedHeight": MaxNodeCoordLimit + 1}); err == nil {
		t.Fatal("out-of-range group metadata.expandedHeight must be rejected")
	}
}

func TestPatchSecurityCoordLimitsAndPrototypePollution(t *testing.T) {
	reg := BuiltinRegistry()
	img, _ := reg.Resolve("image")

	for _, badPath := range []string{"__proto__.polluted", "metadata.__proto__", "constructor.prototype", "position..x", " position.x", ""} {
		if err := ValidatePath(badPath); err == nil {
			t.Fatalf("ValidatePath(%q) must fail", badPath)
		}
		if err := img.ValidatePatch(map[string]any{badPath: "x"}); err == nil {
			t.Fatalf("ValidatePatch(%q) must fail", badPath)
		}
	}

	for _, badVal := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), MaxNodeCoordLimit + 1, -(MaxNodeCoordLimit + 1)} {
		if err := img.ValidatePatch(map[string]any{"position.x": badVal}); err == nil {
			t.Fatalf("ValidatePatch(position.x=%v) must fail", badVal)
		}
	}
	for _, badDim := range []float64{0, -10, math.NaN(), MaxNodeCoordLimit + 1} {
		if err := img.ValidatePatch(map[string]any{"width": badDim}); err == nil {
			t.Fatalf("ValidatePatch(width=%v) must fail", badDim)
		}
	}
	// ApplyPatch 原子性：任一字段失败时不能写入前置合法字段。
	node := map[string]any{"id": "n1", "type": "image", "title": "old"}
	if err := img.ApplyPatch(node, map[string]any{"title": "new", "width": -5.0}); err == nil {
		t.Fatal("ApplyPatch must fail atomically on invalid width")
	}
	if node["title"] != "old" {
		t.Fatalf("ApplyPatch leaked partial mutation: %#v", node)
	}
}

func TestRegistryHashIncludesLimitAndPromptSummary(t *testing.T) {
	reg := BuiltinRegistry()
	h := reg.Hash()
	if !IsValidSnapshotHash(h) {
		t.Fatalf("Registry.Hash() = %q is not valid 64-char hex", h)
	}
	summary := reg.PromptSummary()
	if !strings.Contains(summary, SetVersion) || !strings.Contains(summary, h) || !strings.Contains(summary, "panorama") || !strings.Contains(summary, "character") || !strings.Contains(summary, "product") {
		t.Fatalf("PromptSummary missing required markers: %s", summary)
	}

	// 验证修改 PatchField.Limit 必然改变 Hash()。
	descA := Descriptor{
		Type: "image", Version: SetVersion, Label: "图", Purpose: "p",
		DefaultWidth: 420, DefaultHeight: 236, InputKind: "image",
		CanUpdate: true,
		PatchFields: map[string]PatchField{
			"position.x": {Path: "position.x", Kind: "number", Label: "X", Limit: 1e6},
		},
	}
	descB := descA
	descB.PatchFields = map[string]PatchField{
		"position.x": {Path: "position.x", Kind: "number", Label: "X", Limit: 5e5},
	}
	regA, err := NewRegistry(descA)
	if err != nil {
		t.Fatal(err)
	}
	regB, err := NewRegistry(descB)
	if err != nil {
		t.Fatal(err)
	}
	if regA.Hash() == regB.Hash() {
		t.Fatal("changing PatchField.Limit must change Registry.Hash()")
	}
}

func TestSnapshotHashStabilityAndSemanticMergePreservesNonSemanticFields(t *testing.T) {
	baseDoc := map[string]any{
		"id":                  "canvas-1",
		"title":               "项目A",
		"createdAt":           "2026-01-01T00:00:00Z",
		"updatedAt":           "2026-01-01T00:00:00Z",
		"revision":            float64(1),
		"remoteContentHash":   "abc",
		"viewport":            map[string]any{"x": 10.0, "y": 20.0, "k": 1.0},
		"chatSessions":        []any{map[string]any{"id": "chat-1", "messages": []any{"hi"}}},
		"activeChatId":        "chat-1",
		"agentConfig":         map[string]any{"mode": "auto"},
		"autoTitlePending":    true,
		"pendingAgentRequest": map[string]any{"id": "req-1"},
		"backgroundMode":      "dots",
		"connectionStyle":     "bezier",
		"showImageInfo":       true,
		"sidePanel":           map[string]any{"open": true},
		"agentPanel":          map[string]any{"open": true},
		"customBizMeta":       map[string]any{"tag": "v1"},
		"nodes": []any{
			map[string]any{
				"id":        "n1",
				"type":      "text",
				"title":     "节点1",
				"createdAt": "2026-01-01T00:00:00Z",
				"updatedAt": "2026-01-01T00:00:00Z",
				"metadata": map[string]any{
					"content":            "hello",
					"locked":             false,
					"status":             "idle",
					"fileUploadProgress": 55,
					"progress":           42,
				},
			},
		},
		"connections": []any{},
	}

	h1 := SnapshotHash(baseDoc)
	if !IsValidSnapshotHash(h1) {
		t.Fatalf("invalid SnapshotHash: %q", h1)
	}

	// 变动所有非语义字段（聊天记录、视口、UI 面板、时间戳、revision、瞬态进度、空白 projectId）后哈希必须完全一致。
	mutatedNonSemantic := deepCloneJSONValue(baseDoc).(map[string]any)
	mutatedNonSemantic["id"] = "canvas-other"
	mutatedNonSemantic["revision"] = float64(99)
	mutatedNonSemantic["updatedAt"] = "2026-12-31T23:59:59Z"
	mutatedNonSemantic["viewport"] = map[string]any{"x": 999.0, "y": -50.0, "k": 2.5}
	mutatedNonSemantic["chatSessions"] = []any{map[string]any{"id": "chat-2", "messages": []any{"latest user chat"}}}
	mutatedNonSemantic["activeChatId"] = "chat-2"
	mutatedNonSemantic["sidePanel"] = map[string]any{"open": false}
	mutatedNonSemantic["agentPanel"] = map[string]any{"width": 480}
	mutatedNonSemantic["connectionStyle"] = "step"
	mutatedNonSemantic["projectId"] = "   "
	n1 := mutatedNonSemantic["nodes"].([]any)[0].(map[string]any)
	n1["updatedAt"] = "2026-12-31T23:59:59Z"
	n1["metadata"].(map[string]any)["progress"] = 99
	delete(n1["metadata"].(map[string]any), "fileUploadProgress")

	if h2 := SnapshotHash(mutatedNonSemantic); h1 != h2 {
		t.Fatalf("non-semantic changes must not alter SnapshotHash: %s vs %s", h1, h2)
	}

	// 变动业务状态（如 locked、taskId、未知业务字段）必改哈希。
	mutatedLocked := deepCloneJSONValue(baseDoc).(map[string]any)
	mutatedLocked["nodes"].([]any)[0].(map[string]any)["metadata"].(map[string]any)["locked"] = true
	if SnapshotHash(mutatedLocked) == h1 {
		t.Fatal("changing metadata.locked must change SnapshotHash")
	}
	mutatedUnknown := deepCloneJSONValue(baseDoc).(map[string]any)
	mutatedUnknown["customBizMeta"] = map[string]any{"tag": "v2"}
	if SnapshotHash(mutatedUnknown) == h1 {
		t.Fatal("changing unknown top-level business field must change SnapshotHash (fail-closed)")
	}

	// 空 title 与缺失 nodes/connections 归一化一致。
	if SnapshotHash(map[string]any{"title": "  ", "projectId": ""}) != SnapshotHash(map[string]any{"nodes": []any{}, "connections": []any{}}) {
		t.Fatal("blank title/projectId and missing nodes/connections must normalize identically")
	}

	// 提取语义前像并合并到包含最新聊天记录和编辑后节点的新文档：聊天记录与视口无损保留，语义完全还原！
	semanticRaw, err := ExtractSemanticSnapshot(baseDoc)
	if err != nil {
		t.Fatalf("ExtractSemanticSnapshot: %v", err)
	}
	var semanticCheck map[string]any
	if err := json.Unmarshal(semanticRaw, &semanticCheck); err != nil {
		t.Fatal(err)
	}
	if _, hasChat := semanticCheck["chatSessions"]; hasChat {
		t.Fatal("ExtractSemanticSnapshot must strip chatSessions")
	}
	if SnapshotHash(semanticCheck) != h1 {
		t.Fatalf("extracted semantic snapshot hash mismatch: %s vs %s", SnapshotHash(semanticCheck), h1)
	}

	currentDoc := deepCloneJSONValue(mutatedNonSemantic).(map[string]any)
	currentDoc["title"] = "被 Agent 改过的标题"
	currentDoc["nodes"] = append(currentDoc["nodes"].([]any), map[string]any{"id": "n-agent", "type": "image"})
	currentDoc["extraAfterField"] = "should-be-removed-on-undo"

	if err := MergeSemanticSnapshotIntoDoc(currentDoc, semanticRaw); err != nil {
		t.Fatalf("MergeSemanticSnapshotIntoDoc: %v", err)
	}
	if SnapshotHash(currentDoc) != h1 {
		t.Fatalf("merged doc hash mismatch: got %s want %s", SnapshotHash(currentDoc), h1)
	}
	if currentDoc["activeChatId"] != "chat-2" {
		t.Fatalf("MergeSemanticSnapshotIntoDoc overwrote activeChatId: %v", currentDoc["activeChatId"])
	}
	sessions := currentDoc["chatSessions"].([]any)
	if len(sessions) != 1 || sessions[0].(map[string]any)["id"] != "chat-2" {
		t.Fatalf("MergeSemanticSnapshotIntoDoc lost latest chatSessions: %#v", currentDoc["chatSessions"])
	}
	if currentDoc["viewport"].(map[string]any)["k"] != 2.5 {
		t.Fatalf("MergeSemanticSnapshotIntoDoc overwrote viewport: %#v", currentDoc["viewport"])
	}
	if _, exists := currentDoc["extraAfterField"]; exists {
		t.Fatal("MergeSemanticSnapshotIntoDoc must remove semantic fields added after snapshot")
	}
	if currentDoc["title"] != "项目A" || len(currentDoc["nodes"].([]any)) != 1 {
		t.Fatalf("MergeSemanticSnapshotIntoDoc failed to restore semantic fields: title=%v nodes=%d", currentDoc["title"], len(currentDoc["nodes"].([]any)))
	}
}
