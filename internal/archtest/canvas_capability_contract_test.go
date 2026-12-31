package archtest

import (
	"encoding/json"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/shared/canvascap"
)

// TestCanvasCapabilityCrossEndContract 永久双向对账后端 canvascap.BuiltinRegistry() 与前端：
// 1. web/src/shared/types/canvas-node.ts + web/src/features/canvas/editor/node-registry.ts 的 12 种 CanvasNodeType 与默认宽高；
// 2. web/src/features/canvas/connection/policy.ts 的连线策略矩阵；
// 3. internal/modules/agent/toolcatalog/specs/query_canvas_nodes.json 的 type.enum；
// 4. 角色卡（character）与商品卡（product）作为一等基础节点与 group 分组补丁字段前后端保护一致；
// 5. Agent NodeSize 与单步 CAS 撤销 DTO 契约完整且旧 ReverseCanvas 双轨已物理移除。
func TestCanvasCapabilityCrossEndContract(t *testing.T) {
	reg := canvascap.BuiltinRegistry()
	backendTypes := reg.Types()
	if len(backendTypes) != 13 {
		t.Fatalf("BuiltinRegistry 应声明精确 13 种基础节点类型，实际 %d: %v", len(backendTypes), backendTypes)
	}

	// 1. 解析前端 CanvasNodeType 枚举定义并双向核对 12 种基础类型名。
	canvasNodeTS := readRepoFile(t, "web/src/shared/types/canvas-node.ts")
	enumMatch := regexp.MustCompile(`export\s+enum\s+CanvasNodeType\s*\{([\s\S]*?)\}`).FindStringSubmatch(canvasNodeTS)
	if len(enumMatch) != 2 {
		t.Fatal("无法在 web/src/shared/types/canvas-node.ts 中解析 export enum CanvasNodeType")
	}
	entryRe := regexp.MustCompile(`([A-Za-z0-9_]+)\s*=\s*"([a-z0-9_-]+)"`)
	enumMemberToType := map[string]string{}
	frontendTypes := make([]string, 0, 12)
	for _, m := range entryRe.FindAllStringSubmatch(enumMatch[1], -1) {
		enumMemberToType[m[1]] = m[2]
		frontendTypes = append(frontendTypes, m[2])
	}
	sort.Strings(frontendTypes)
	if !reflect.DeepEqual(frontendTypes, backendTypes) {
		t.Fatalf("前后端基础节点类型枚举漂移: frontend=%v backend=%v", frontendTypes, backendTypes)
	}

	// 2. 解析 web/src/features/canvas/editor/node-registry.ts 的 PANORAMA_NODE_SIZE 与 13 节点默认宽高。
	registryTS := readRepoFile(t, "web/src/features/canvas/editor/node-registry.ts")
	panoMatch := regexp.MustCompile(`PANORAMA_NODE_SIZE\s*=\s*\{\s*width:\s*(\d+)\s*,\s*height:\s*(\d+)\s*\}`).FindStringSubmatch(registryTS)
	if len(panoMatch) != 3 {
		t.Fatal("无法在 node-registry.ts 解析 PANORAMA_NODE_SIZE")
	}
	panoW, _ := strconv.ParseFloat(panoMatch[1], 64)
	panoH, _ := strconv.ParseFloat(panoMatch[2], 64)
	if bw, bh, ok := reg.DefaultSize("panorama"); !ok || bw != panoW || bh != panoH {
		t.Fatalf("panorama 默认尺寸漂移: frontend=%.0f×%.0f backend=%.0f×%.0f", panoW, panoH, bw, bh)
	}

	// 提取 CANVAS_NODE_REGISTRY 主体并逐枚举成员校验 width / height。
	regStart := strings.Index(registryTS, "export const CANVAS_NODE_REGISTRY")
	regEnd := strings.Index(registryTS, "} satisfies Record<CanvasNodeType, CanvasNodeSpec>;")
	if regStart < 0 || regEnd <= regStart {
		t.Fatal("无法在 node-registry.ts 定位 CANVAS_NODE_REGISTRY 块")
	}
	regBlock := registryTS[regStart:regEnd]
	blockHeaderRe := regexp.MustCompile(`\[CanvasNodeType\.([A-Za-z0-9_]+)\]\s*:\s*\{`)
	matches := blockHeaderRe.FindAllStringSubmatchIndex(regBlock, -1)
	if len(matches) != len(backendTypes) {
		t.Fatalf("node-registry.ts CANVAS_NODE_REGISTRY 条目数 %d != 后端 %d", len(matches), len(backendTypes))
	}
	widthRe := regexp.MustCompile(`\bwidth:\s*(\d+)`)
	heightRe := regexp.MustCompile(`\bheight:\s*(\d+)`)
	seenRegistryTypes := map[string]bool{}
	for idx, loc := range matches {
		member := regBlock[loc[2]:loc[3]]
		nodeType, ok := enumMemberToType[member]
		if !ok {
			t.Fatalf("CANVAS_NODE_REGISTRY 引用未知枚举成员 CanvasNodeType.%s", member)
		}
		seenRegistryTypes[nodeType] = true
		segEnd := len(regBlock)
		if idx+1 < len(matches) {
			segEnd = matches[idx+1][0]
		}
		body := regBlock[loc[1]:segEnd]
		var fw, fh float64
		if strings.Contains(body, "...PANORAMA_NODE_SIZE") {
			fw, fh = panoW, panoH
		} else {
			wm := widthRe.FindStringSubmatch(body)
			hm := heightRe.FindStringSubmatch(body)
			if len(wm) != 2 || len(hm) != 2 {
				t.Fatalf("无法解析 node-registry.ts 中 %s 的 width/height", nodeType)
			}
			fw, _ = strconv.ParseFloat(wm[1], 64)
			fh, _ = strconv.ParseFloat(hm[1], 64)
		}
		bw, bh, ok := reg.DefaultSize(nodeType)
		if !ok || bw != fw || bh != fh {
			t.Errorf("节点 %q 默认尺寸漂移: frontend=%.0f×%.0f backend=%.0f×%.0f", nodeType, fw, fh, bw, bh)
		}
		agentSize := agentservice.NodeSize(nodeType)
		if agentSize.Width != bw || agentSize.Height != bh {
			t.Errorf("Agent service.NodeSize(%q) 漂移: agent=%.0f×%.0f canvascap=%.0f×%.0f", nodeType, agentSize.Width, agentSize.Height, bw, bh)
		}
	}
	for _, nodeType := range backendTypes {
		if !seenRegistryTypes[nodeType] {
			t.Errorf("node-registry.ts 缺少节点类型 %q", nodeType)
		}
	}

	// 3. 核对 web/src/features/canvas/connection/policy.ts 与 canvascap 13 节点连线矩阵 100% 一致。
	policyTS := readRepoFile(t, "web/src/features/canvas/connection/policy.ts")
	for _, snippet := range []string{
		`node.type === Type.Image || node.type === Type.Panorama || node.type === Type.ColorGrade || node.type === Type.MediaConversion`,
		`const isAnchorCard = (node: Node) => node.type === Type.Character || node.type === Type.Product;`,
		`first.type === Type.Group || second.type === Type.Group`,
		`first.type === Type.Note || second.type === Type.Note`,
		`first.type === Type.Config && second.type === Type.Config`,
		`target.type === Type.Character || target.type === Type.Product`,
		`target.type === Type.Director && !visual(source) && !isAnchorCard(source)`,
		`source.type === Type.Director && !visual(target) && target.type !== Type.Video`,
		`capability === "image" && input.videoCount`,
		`(capability === "image" || capability === "text") && input.audioCount`,
		`capability === "audio" && (input.videoCount || input.productCount)`,
	} {
		if !strings.Contains(policyTS, snippet) {
			t.Errorf("前端连线策略 policy.ts 缺少权威约束片段: %s", snippet)
		}
	}
	assertConn := func(fromType, toType string, wantAllowed bool) {
		t.Helper()
		err := reg.ValidateConnection(
			map[string]any{"id": "from-" + fromType, "type": fromType},
			map[string]any{"id": "to-" + toType, "type": toType},
		)
		if wantAllowed && err != nil {
			t.Errorf("连线 %s -> %s 应允许，但被拒绝: %v", fromType, toType, err)
		}
		if !wantAllowed && err == nil {
			t.Errorf("连线 %s -> %s 应拒绝，但被放行", fromType, toType)
		}
	}
	// group 与 note 全部禁连。
	for _, other := range backendTypes {
		assertConn("group", other, false)
		assertConn(other, "group", false)
		assertConn("note", other, false)
		assertConn(other, "note", false)
	}
	// character 与 product 均为纯源锚点节点（CanTarget=false），任意节点连入全部拒绝。
	for _, other := range backendTypes {
		assertConn(other, "character", false)
		assertConn(other, "product", false)
	}
	// config ↔ config 禁连。
	assertConn("config", "config", false)
	// director 作为目标仅接受视觉节点（image / panorama / colorgrade / media-conversion）及资产卡（character / product），
	// 作为源仅允许输出至视觉节点或 video。
	isVisual := func(t string) bool {
		return t == "image" || t == "panorama" || t == "colorgrade" || t == "media-conversion"
	}
	for _, other := range backendTypes {
		assertConn("director", other, isVisual(other) || other == "video")
		assertConn(other, "director", isVisual(other) || other == "character" || other == "product")
	}
	// character 作为源可连入视觉、视频、文本、配置、导演台、调色、预处理与音频；
	// product 作为源可连入上述除音频外的全部下游节点，连入音频拒绝。
	for _, target := range []string{"image", "panorama", "video", "text", "config", "director", "colorgrade", "media-conversion", "audio"} {
		assertConn("character", target, true)
	}
	for _, target := range []string{"image", "panorama", "video", "text", "config", "director", "colorgrade", "media-conversion"} {
		assertConn("product", target, true)
	}
	assertConn("product", "audio", false)
	// 媒体目标输入拒绝矩阵。
	assertConn("video", "image", false)
	assertConn("audio", "image", false)
	assertConn("video", "panorama", false)
	assertConn("audio", "panorama", false)
	assertConn("video", "colorgrade", false)
	assertConn("audio", "colorgrade", false)
	assertConn("video", "media-conversion", false)
	assertConn("audio", "media-conversion", false)
	assertConn("image", "colorgrade", true)
	assertConn("colorgrade", "image", true)
	assertConn("image", "media-conversion", true)
	assertConn("media-conversion", "image", true)
	assertConn("audio", "text", false)
	assertConn("video", "audio", false)
	// 典型合法连线。
	assertConn("text", "image", true)
	assertConn("image", "video", true)
	assertConn("panorama", "video", true)
	assertConn("audio", "video", true)
	assertConn("text", "audio", true)

	// 4. 核对 agent toolcatalog query_canvas_nodes.json 的 type.enum 与 BuiltinRegistry().Types() 一致。
	querySpecRaw := readRepoFile(t, "internal/modules/agent/toolcatalog/specs/query_canvas_nodes.json")
	var querySpec struct {
		InputSchema struct {
			Properties struct {
				Type struct {
					Enum []string `json:"enum"`
				} `json:"type"`
			} `json:"properties"`
		} `json:"inputSchema"`
	}
	if err := json.Unmarshal([]byte(querySpecRaw), &querySpec); err != nil {
		t.Fatalf("解析 query_canvas_nodes.json 失败: %v", err)
	}
	specEnum := append([]string(nil), querySpec.InputSchema.Properties.Type.Enum...)
	sort.Strings(specEnum)
	if !reflect.DeepEqual(specEnum, backendTypes) {
		t.Fatalf("query_canvas_nodes.json type.enum 与 canvascap 漂移: spec=%v backend=%v", specEnum, backendTypes)
	}

	// 5. 角色卡（character）/ 商品卡（product）一等基础节点与 group 分组补丁字段前后端保护一致。
	if strings.Contains(canvasNodeTS, `workflowKind?: "character"`) {
		t.Fatal("canvas-node.ts 禁止残留旧 workflowKind?: \"character\" 变体类型声明")
	}
	for _, cardDecl := range []string{
		`characterCard?: CanvasCharacterCardData;`,
		`productCard?: CanvasProductCardData;`,
	} {
		if !strings.Contains(canvasNodeTS, cardDecl) {
			t.Fatalf("canvas-node.ts 缺少资产卡字段类型声明: %s", cardDecl)
		}
	}
	for _, cardType := range []string{"character", "product"} {
		cardDesc, ok := reg.Resolve(cardType)
		if !ok || cardDesc.Type != cardType {
			t.Fatalf("canvascap 缺少一等基础节点 %q: ok=%v desc=%+v", cardType, ok, cardDesc)
		}
		if cardDesc.DefaultWidth != 280 || cardDesc.DefaultHeight != 360 {
			t.Fatalf("节点 %q 默认尺寸应为 280×360，实际 %.0f×%.0f", cardType, cardDesc.DefaultWidth, cardDesc.DefaultHeight)
		}
		if cardDesc.Connection.CanTarget {
			t.Fatalf("节点 %q 禁止作为连线目标 (CanTarget 必须为 false)", cardType)
		}
		if _, forbidden := cardDesc.PatchFields["metadata.content"]; forbidden {
			t.Fatalf("节点 %q 禁止暴露 metadata.content 补丁字段", cardType)
		}
	}
	groupDesc, ok := reg.Resolve("group")
	if !ok {
		t.Fatal("canvascap 缺少 group 描述器")
	}
	if _, deprecated := groupDesc.PatchFields["metadata.color"]; deprecated {
		t.Fatal("group 补丁字段不得保留漂移键 metadata.color，应使用 metadata.accentColor")
	}
	accentField, hasAccent := groupDesc.PatchFields["metadata.accentColor"]
	if !hasAccent {
		t.Fatal("group 补丁字段缺少 metadata.accentColor")
	}
	accentMatch := regexp.MustCompile(`export\s+type\s+CanvasGroupAccentColor\s*=\s*([^;]+);`).FindStringSubmatch(canvasNodeTS)
	if len(accentMatch) != 2 {
		t.Fatal("无法在 web/src/shared/types/canvas-node.ts 中解析 CanvasGroupAccentColor")
	}
	var frontendAccents []string
	for _, m := range regexp.MustCompile(`"([a-z0-9_-]+)"`).FindAllStringSubmatch(accentMatch[1], -1) {
		frontendAccents = append(frontendAccents, m[1])
	}
	backendAccents := append([]string(nil), accentField.EnumValues...)
	sort.Strings(frontendAccents)
	sort.Strings(backendAccents)
	if !reflect.DeepEqual(frontendAccents, backendAccents) {
		t.Fatalf("group metadata.accentColor 枚举前后端漂移: frontend=%v backend=%v", frontendAccents, backendAccents)
	}
	expandedField, hasExpanded := groupDesc.PatchFields["metadata.expandedHeight"]
	if !hasExpanded || expandedField.Kind != "number" || expandedField.Limit != canvascap.MaxNodeCoordLimit || !expandedField.Positive {
		t.Fatalf("group metadata.expandedHeight 定义异常: %+v", expandedField)
	}
	if !strings.Contains(canvasNodeTS, `expandedHeight?: number;`) {
		t.Fatal("canvas-node.ts 缺少 expandedHeight?: number 类型声明")
	}
	groupKindField, hasGroupKind := groupDesc.PatchFields["metadata.groupKind"]
	if !hasGroupKind || groupKindField.Kind != "enum" || len(groupKindField.EnumValues) != 2 {
		t.Fatalf("group metadata.groupKind 定义异常: %+v", groupKindField)
	}
	if !strings.Contains(canvasNodeTS, `groupKind?: CanvasGroupKind;`) {
		t.Fatal("canvas-node.ts 缺少 groupKind?: CanvasGroupKind 类型声明")
	}

	// 6. POST /api/v1/agent/runs/:id/undo 与单步撤销回执前后端双向契约强校验。
	assertStructJSONTags(t, reflect.TypeOf(agentdto.UndoCanvasStepRequest{}), []string{"stepId", "expectedSnapshotHash", "reason"})
	assertStructJSONTags(t, reflect.TypeOf(agentdto.UndoCanvasStepResponse{}), []string{"accepted", "canvasId", "stepId", "snapshotHash", "revision"})
	assertStructJSONTags(t, reflect.TypeOf(agentdto.CanvasUndoReceipt{}), []string{"runId", "canvasId", "stepId", "expectedSnapshotHash"})
	assertStructJSONTags(t, reflect.TypeOf(agentdto.CanvasUndonePayload{}), []string{"canvasId", "stepId", "snapshotHash", "revision", "reason"})
	assertStructJSONTags(t, reflect.TypeOf(agentdto.ToolCompletedPayload{}), []string{"callId", "name", "undo", "undoStatus"})
	assertStructJSONTags(t, reflect.TypeOf(agentdto.CanvasChangedPayload{}), []string{"revision", "undo"})

	agentSchemasTS := readRepoFile(t, "web/src/features/canvas/services/api/agent-run/schemas.ts")
	agentTypesTS := readRepoFile(t, "web/src/features/canvas/services/api/agent-run/types.ts")
	agentHTTPTS := readRepoFile(t, "web/src/features/canvas/services/api/agent-run/http.ts")
	for _, snippet := range []string{
		`canvasUndoReceiptSchema = z.strictObject`,
		`undoAgentCanvasStepResponseSchema = z.strictObject`,
		`canvasUndonePayloadSchema = z.strictObject`,
		`makeEventEnvelopeSchema("canvas_undone", canvasUndonePayloadSchema)`,
		`undo: canvasUndoReceiptSchema.optional()`,
		`undoStatus: z.enum(["applied", "undone"]).optional()`,
	} {
		if !strings.Contains(agentSchemasTS, snippet) {
			t.Errorf("前端 agent-run/schemas.ts 缺少撤销协议契约片段: %s", snippet)
		}
	}
	for _, snippet := range []string{"stepId: string;", "expectedSnapshotHash: string;", "reason?: string;"} {
		if !strings.Contains(agentTypesTS, snippet) {
			t.Errorf("前端 agent-run/types.ts UndoAgentCanvasStepInput 缺少字段: %s", snippet)
		}
	}
	if !strings.Contains(agentHTTPTS, `/agent/runs/${encodeURIComponent(runId)}/undo`) {
		t.Error("前端 agent-run/http.ts 缺少 POST /agent/runs/:id/undo 请求路径")
	}

	// 7. 确认旧 ReverseCanvas 与 actions/decide 的 decision="undo" 双轨已彻底移除。
	actionsSrc := readRepoFile(t, "internal/modules/agent/application/actions.go")
	if strings.Contains(actionsSrc, `d.Decision == "undo"`) || strings.Contains(actionsSrc, "ReverseCanvas") || strings.Contains(actionsSrc, "UndoAtomically") {
		t.Fatal("actions.go 不得保留旧 ReverseCanvas / decision==\"undo\" / UndoAtomically 双轨代码")
	}
}

func assertStructJSONTags(t *testing.T, typ reflect.Type, required []string) {
	t.Helper()
	tags := map[string]bool{}
	for i := 0; i < typ.NumField(); i++ {
		raw := typ.Field(i).Tag.Get("json")
		if raw == "" || raw == "-" {
			continue
		}
		name := strings.Split(raw, ",")[0]
		if name != "" {
			tags[name] = true
		}
	}
	for _, req := range required {
		if !tags[req] {
			t.Errorf("%s 缺少必需的 JSON tag %q（已有：%v）", typ.Name(), req, tags)
		}
	}
}
