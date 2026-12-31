package service

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	"mfncanvas/internal/modules/canvas/document"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/canvascap"
)

const (
	maxBridgeCanvasOpsPerBatch = 25
	maxSummaryNodes            = 120
	maxSummaryConnections      = 200
	defaultPlacementGap        = 48.0
)

// ResourceBinding 携带已核验归属并完成素材库幂等登记的媒体资源元数据，供画布媒体节点安全绑定。
type ResourceBinding struct {
	ResourceID string
	AssetID    string
	Kind       string
	MimeType   string
	SizeBytes  int64
	Width      int
	Height     int
	DurationMs int64
}

// ExtractReferencedResourceIDs 预扫描批量画布操作中引用的全部 resourceId，供应用层一次性核验并幂等登记素材。
func ExtractReferencedResourceIDs(ops []map[string]any) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(raw string) {
		id := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "resource:"))
		if id == "" {
			return
		}
		if _, exists := seen[id]; exists {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	for _, op := range ops {
		add(strVal(op["resourceId"]))
		if patch, ok := op["patch"].(map[string]any); ok {
			add(strVal(patch["resourceId"]))
		}
	}
	return out
}

// ProjectCanvasRead 按 summary（省 Token）、full（全量）或单 nodeId 精准投影画布内容。
func ProjectCanvasRead(
	canvasID, title, description, updatedAt string,
	revision int64,
	rawDoc map[string]any,
	opts bridgedto.GetCanvasOptions,
) (bridgedto.CanvasReadResponse, error) {
	nodes := cloneObjectSlice(rawDoc["nodes"])
	conns := normalizeConnectionsForRead(cloneObjectSlice(rawDoc["connections"]))
	for _, n := range nodes {
		projectNodeReadFields(n)
	}
	resolvedTitle := strings.TrimSpace(title)
	if resolvedTitle == "" {
		resolvedTitle = firstNonEmptyStr(strVal(rawDoc["title"]), strVal(rawDoc["name"]), canvasID)
	}
	resolvedDesc := strings.TrimSpace(description)
	if resolvedDesc == "" {
		resolvedDesc = strVal(rawDoc["description"])
	}

	if targetNodeID := strings.TrimSpace(opts.NodeID); targetNodeID != "" {
		for _, n := range nodes {
			if strVal(n["id"]) == targetNodeID {
				return bridgedto.CanvasReadResponse{
					CanvasID: canvasID,
					Title:    resolvedTitle,
					Revision: revision,
					Node:     n,
				}, nil
			}
		}
		return bridgedto.CanvasReadResponse{}, kernel.NotFound("画布中不存在该节点: " + targetNodeID)
	}

	if strings.EqualFold(strings.TrimSpace(opts.Mode), "full") {
		return bridgedto.CanvasReadResponse{
			ID:              canvasID,
			Mode:            "full",
			Title:           resolvedTitle,
			Description:     resolvedDesc,
			Revision:        revision,
			NodeCount:       len(nodes),
			ConnectionCount: len(conns),
			TruncatedNodes:  false,
			Nodes:           nodes,
			Connections:     conns,
			UpdatedAt:       updatedAt,
		}, nil
	}

	summaries := make([]map[string]any, 0, min(len(nodes), maxSummaryNodes))
	for i, n := range nodes {
		if i >= maxSummaryNodes {
			break
		}
		item := map[string]any{
			"id":       n["id"],
			"type":     n["type"],
			"title":    n["title"],
			"content":  SanitizeText(strVal(n["content"]), 240, ""),
			"position": n["position"],
		}
		if resID := strVal(n["resourceId"]); resID != "" {
			item["resourceId"] = resID
		}
		summaries = append(summaries, item)
	}
	return bridgedto.CanvasReadResponse{
		ID:              canvasID,
		Mode:            "summary",
		Title:           resolvedTitle,
		Description:     resolvedDesc,
		Revision:        revision,
		NodeCount:       len(nodes),
		ConnectionCount: len(conns),
		TruncatedNodes:  len(nodes) > maxSummaryNodes,
		Nodes:           summaries,
		Connections:     conns[:min(len(conns), maxSummaryConnections)],
		UpdatedAt:       updatedAt,
	}, nil
}

// BuildCanvasDocumentOperations 将 CLI / MCP 的高层画布批量操作（13 类节点）校验并转换为权威 document.Operation 序列。
func BuildCanvasDocumentOperations(
	rawDoc map[string]any,
	ops []map[string]any,
	bindings map[string]ResourceBinding,
) ([]document.Operation, int, int, error) {
	if len(ops) == 0 || len(ops) > maxBridgeCanvasOpsPerBatch {
		return nil, 0, 0, kernel.BadRequest("ops 数量必须在 1 到 25 之间")
	}
	reg := canvascap.BuiltinRegistry()
	beforeDoc, err := deepCloneMap(rawDoc)
	if err != nil {
		return nil, 0, 0, kernel.BadRequest("画布文档无法解析")
	}
	afterDoc, err := deepCloneMap(rawDoc)
	if err != nil {
		return nil, 0, 0, kernel.BadRequest("画布文档无法解析")
	}
	nodes := cloneObjectSlice(afterDoc["nodes"])
	conns := cloneObjectSlice(afterDoc["connections"])
	applied := 0

	for _, op := range ops {
		opType := strings.TrimSpace(strVal(op["type"]))
		switch opType {
		case "add_node":
			nodeID := strings.TrimSpace(strVal(op["nodeId"]))
			if nodeID == "" {
				nodeID = NewPrefixedID("node_")
			}
			if findNodeByID(nodes, nodeID) != nil {
				return nil, 0, 0, kernel.BadRequest("节点 ID 已存在: " + nodeID)
			}
			node, buildErr := buildNewCanvasNode(reg, nodes, nodeID, op, bindings)
			if buildErr != nil {
				return nil, 0, 0, buildErr
			}
			if fromID := strings.TrimSpace(strVal(op["connectFrom"])); fromID != "" {
				fromNode := findNodeByID(nodes, fromID)
				if fromNode == nil {
					return nil, 0, 0, kernel.NotFound("连线起点节点不存在: " + fromID)
				}
				if connErr := reg.ValidateConnection(fromNode, node); connErr != nil {
					return nil, 0, 0, kernel.BadRequest(connErr.Error())
				}
				conns = append(conns, newCanvasEdge(fromID, nodeID))
			}
			nodes = append(nodes, node)
			applied++

		case "update_node":
			targetID := strings.TrimSpace(strVal(op["nodeId"]))
			patch, _ := op["patch"].(map[string]any)
			if targetID == "" || len(patch) == 0 {
				return nil, 0, 0, kernel.BadRequest("update_node 必须提供 nodeId 和非空 patch")
			}
			target := findNodeByID(nodes, targetID)
			if target == nil {
				return nil, 0, 0, kernel.NotFound("目标节点不存在: " + targetID)
			}
			if updErr := applyNodePatch(reg, target, patch, bindings); updErr != nil {
				return nil, 0, 0, updErr
			}
			applied++

		case "connect_nodes":
			fromID, toID := connectionEndpoints(op)
			if fromID == "" || toID == "" {
				return nil, 0, 0, kernel.BadRequest("connect_nodes 必须提供 fromNodeId 和 toNodeId")
			}
			fromNode := findNodeByID(nodes, fromID)
			if fromNode == nil {
				return nil, 0, 0, kernel.NotFound("连线起点节点不存在: " + fromID)
			}
			toNode := findNodeByID(nodes, toID)
			if toNode == nil {
				return nil, 0, 0, kernel.NotFound("连线终点节点不存在: " + toID)
			}
			if connErr := reg.ValidateConnection(fromNode, toNode); connErr != nil {
				return nil, 0, 0, kernel.BadRequest(connErr.Error())
			}
			if !edgeExists(conns, fromID, toID) {
				conns = append(conns, newCanvasEdge(fromID, toID))
				applied++
			}

		case "disconnect_nodes":
			edgeID := firstNonEmptyStr(strVal(op["connectionId"]), strVal(op["edgeId"]), strVal(op["id"]))
			fromID, toID := connectionEndpoints(op)
			if edgeID == "" && (fromID == "" || toID == "") {
				return nil, 0, 0, kernel.BadRequest("disconnect_nodes 必须提供 connectionId 或 fromNodeId 和 toNodeId")
			}
			keptConns := make([]map[string]any, 0, len(conns))
			removed := 0
			for _, c := range conns {
				cid := strings.TrimSpace(strVal(c["id"]))
				f, t := connectionEndpoints(c)
				if (edgeID != "" && cid == edgeID) || (fromID != "" && toID != "" && f == fromID && t == toID) {
					removed++
					continue
				}
				keptConns = append(keptConns, c)
			}
			conns = keptConns
			if removed > 0 {
				applied += removed
			}

		case "delete_node":
			targetID := strings.TrimSpace(strVal(op["nodeId"]))
			if targetID == "" {
				return nil, 0, 0, kernel.BadRequest("delete_node 必须提供 nodeId")
			}
			if findNodeByID(nodes, targetID) == nil {
				return nil, 0, 0, kernel.NotFound("目标节点不存在: " + targetID)
			}
			keptNodes := make([]map[string]any, 0, len(nodes)-1)
			for _, n := range nodes {
				if strVal(n["id"]) != targetID {
					keptNodes = append(keptNodes, n)
				}
			}
			nodes = keptNodes
			keptConns := make([]map[string]any, 0, len(conns))
			for _, c := range conns {
				fromID, toID := connectionEndpoints(c)
				if fromID == targetID || toID == targetID {
					continue
				}
				keptConns = append(keptConns, c)
			}
			conns = keptConns
			applied++

		default:
			return nil, 0, 0, kernel.BadRequest("不支持的画布操作类型: " + opType)
		}
	}

	afterDoc["nodes"] = nodes
	afterDoc["connections"] = conns
	docOps := document.DiffDocuments(beforeDoc, afterDoc)
	return docOps, applied, len(nodes), nil
}

func buildNewCanvasNode(
	reg *canvascap.Registry,
	existing []map[string]any,
	id string,
	op map[string]any,
	bindings map[string]ResourceBinding,
) (map[string]any, error) {
	resID := strings.TrimSpace(strings.TrimPrefix(strVal(op["resourceId"]), "resource:"))
	inferredType := ""
	if b, ok := bindings[resID]; ok && b.Kind != "" && reg.HasType(b.Kind) {
		inferredType = b.Kind
	}
	nodeType := firstNonEmptyStr(strings.TrimSpace(strVal(op["nodeType"])), strings.TrimSpace(strVal(op["typeName"])), inferredType, "text")
	desc, ok := reg.Resolve(nodeType)
	if !ok {
		return nil, kernel.BadRequest(fmt.Sprintf("不支持的画布节点类型 %q（支持 13 类基础节点：%s）", nodeType, strings.Join(reg.Types(), ", ")))
	}

	width, height := desc.DefaultWidth, desc.DefaultHeight
	if w, ok := numVal(op["width"]); ok {
		if err := canvascap.ValidateFiniteLimit(w, canvascap.MaxNodeCoordLimit, true); err != nil {
			return nil, kernel.BadRequest("节点宽度无效: " + err.Error())
		}
		width = w
	}
	if h, ok := numVal(op["height"]); ok {
		if err := canvascap.ValidateFiniteLimit(h, canvascap.MaxNodeCoordLimit, true); err != nil {
			return nil, kernel.BadRequest("节点高度无效: " + err.Error())
		}
		height = h
	}
	posX, posY := computeAutoLayoutSlot(existing, width, height, strings.TrimSpace(strVal(op["afterNodeId"])))
	if rawPos, ok := op["position"].(map[string]any); ok && rawPos != nil {
		if x, hasX := numVal(rawPos["x"]); hasX {
			if err := canvascap.ValidateFiniteLimit(x, canvascap.MaxNodeCoordLimit, false); err != nil {
				return nil, kernel.BadRequest("position.x 无效: " + err.Error())
			}
			posX = x
		}
		if y, hasY := numVal(rawPos["y"]); hasY {
			if err := canvascap.ValidateFiniteLimit(y, canvascap.MaxNodeCoordLimit, false); err != nil {
				return nil, kernel.BadRequest("position.y 无效: " + err.Error())
			}
			posY = y
		}
	}

	meta := defaultMetadataForDescriptor(desc)
	if extra, ok := op["metadata"].(map[string]any); ok && extra != nil {
		for k, v := range extra {
			if err := canvascap.ValidatePath(k); err != nil {
				return nil, kernel.BadRequest(err.Error())
			}
			meta[k] = v
		}
	}
	if rawContent, hasContent := op["content"]; hasContent && rawContent != nil {
		text, isStr := rawContent.(string)
		if !isStr {
			return nil, kernel.BadRequest("节点 content 必须是字符串")
		}
		if err := applyTextOrPromptToMetadata(desc, meta, text); err != nil {
			return nil, err
		}
	}
	if rawPrompt, hasPrompt := op["prompt"]; hasPrompt && rawPrompt != nil {
		text, isStr := rawPrompt.(string)
		if !isStr {
			return nil, kernel.BadRequest("节点 prompt 必须是字符串")
		}
		if utf8.RuneCountInString(text) > 20000 {
			return nil, kernel.BadRequest("提示词长度超出上限")
		}
		meta["prompt"] = text
	}
	if resID != "" {
		binding, exists := bindings[resID]
		if !exists {
			return nil, kernel.NotFound("绑定资源不存在或未就绪: " + resID)
		}
		if err := applyResourceToNodeMetadata(desc, meta, binding); err != nil {
			return nil, err
		}
		if binding.Width > 0 && binding.Height > 0 && op["width"] == nil && op["height"] == nil && (desc.Type == "image" || desc.Type == "video") {
			height = math.Round(width * float64(binding.Height) / float64(binding.Width))
			if height < 120 {
				height = 120
			}
		}
	}

	title := SanitizeText(strVal(op["title"]), 200, desc.Label)
	return map[string]any{
		"id":       id,
		"type":     desc.Type,
		"title":    title,
		"width":    width,
		"height":   height,
		"position": map[string]any{"x": posX, "y": posY},
		"metadata": meta,
	}, nil
}

func applyNodePatch(
	reg *canvascap.Registry,
	node map[string]any,
	patch map[string]any,
	bindings map[string]ResourceBinding,
) error {
	nodeType := strings.TrimSpace(strVal(node["type"]))
	desc, ok := reg.Resolve(nodeType)
	if !ok {
		return kernel.BadRequest("未知的现有节点类型: " + nodeType)
	}
	meta, _ := node["metadata"].(map[string]any)
	if meta == nil {
		meta = defaultMetadataForDescriptor(desc)
		node["metadata"] = meta
	}

	declPatch := make(map[string]any)
	for key, val := range patch {
		switch key {
		case "title", "width", "height", "position.x", "position.y":
			declPatch[key] = val
		case "position":
			pos, isObj := val.(map[string]any)
			if !isObj || len(pos) == 0 {
				return kernel.BadRequest("position 必须是包含 x 或 y 的对象")
			}
			for axis, coord := range pos {
				if axis != "x" && axis != "y" {
					return kernel.BadRequest("不支持的坐标字段: " + axis)
				}
				declPatch["position."+axis] = coord
			}
		case "content":
			text, isStr := val.(string)
			if !isStr {
				return kernel.BadRequest("content 必须是字符串")
			}
			if err := applyTextOrPromptToMetadata(desc, meta, text); err != nil {
				return err
			}
		case "prompt":
			text, isStr := val.(string)
			if !isStr {
				return kernel.BadRequest("prompt 必须是字符串")
			}
			declPatch["metadata.prompt"] = text
		case "metadata":
			metaPatch, isObj := val.(map[string]any)
			if !isObj || len(metaPatch) == 0 {
				return kernel.BadRequest("metadata 必须是非空 JSON 对象")
			}
			for subKey, subVal := range metaPatch {
				if _, allowed := desc.PatchFields["metadata."+subKey]; !allowed {
					return kernel.BadRequest(fmt.Sprintf("节点类型 %q 不支持更新字段 %q", nodeType, "metadata."+subKey))
				}
				declPatch["metadata."+subKey] = subVal
			}
		case "resourceId":
			resID := strings.TrimSpace(strings.TrimPrefix(strVal(val), "resource:"))
			binding, exists := bindings[resID]
			if !exists {
				return kernel.NotFound("绑定资源不存在或未就绪: " + resID)
			}
			if err := applyResourceToNodeMetadata(desc, meta, binding); err != nil {
				return err
			}
		default:
			if strings.HasPrefix(key, "metadata.") {
				declPatch[key] = val
			} else if _, allowed := desc.PatchFields["metadata."+key]; allowed {
				declPatch["metadata."+key] = val
			} else {
				return kernel.BadRequest(fmt.Sprintf("节点类型 %q 不支持更新字段 %q", nodeType, key))
			}
		}
	}
	if len(declPatch) > 0 {
		if err := desc.ApplyPatch(node, declPatch); err != nil {
			return kernel.BadRequest(err.Error())
		}
	}
	return nil
}

func defaultMetadataForDescriptor(desc canvascap.Descriptor) map[string]any {
	switch desc.Type {
	case "text":
		return map[string]any{"content": ""}
	case "note":
		return map[string]any{"content": "", "accentColor": "amber"}
	case "config":
		return map[string]any{"generationMode": "image", "prompt": "", "content": ""}
	case "group":
		return map[string]any{"collapsed": false, "accentColor": "slate"}
	case "colorgrade":
		return map[string]any{"brightness": 0, "contrast": 0, "saturation": 0, "hue": 0}
	case "media-conversion":
		return map[string]any{"preset": "canny"}
	default:
		if desc.GenerationMode != "" {
			return map[string]any{"status": "idle", "prompt": ""}
		}
		return map[string]any{}
	}
}

func applyTextOrPromptToMetadata(desc canvascap.Descriptor, meta map[string]any, text string) error {
	switch desc.Type {
	case "text":
		if utf8.RuneCountInString(text) > 100000 {
			return kernel.BadRequest("文本节点正文超出 100000 字符上限")
		}
		if meta["content"] != text {
			delete(meta, "richText")
		}
		meta["content"] = text
	case "note":
		if utf8.RuneCountInString(text) > 10000 {
			return kernel.BadRequest("便笺节点正文超出 10000 字符上限")
		}
		meta["content"] = text
	case "config":
		if utf8.RuneCountInString(text) > 20000 {
			return kernel.BadRequest("配置节点提示词超出 20000 字符上限")
		}
		meta["content"] = text
		meta["prompt"] = text
	default:
		if _, hasPrompt := desc.PatchFields["metadata.prompt"]; hasPrompt {
			if utf8.RuneCountInString(text) > 20000 {
				return kernel.BadRequest("提示词超出 20000 字符上限")
			}
			meta["prompt"] = text
			meta["composerContent"] = text
			return nil
		}
		return kernel.BadRequest(fmt.Sprintf("%s节点不支持直接写入文本正文", desc.Label))
	}
	return nil
}

func applyResourceToNodeMetadata(desc canvascap.Descriptor, meta map[string]any, b ResourceBinding) error {
	switch desc.Type {
	case "image", "panorama", "video", "audio":
	default:
		return kernel.BadRequest(fmt.Sprintf("%s节点不支持直接绑定媒体文件资源", desc.Label))
	}
	meta["storageKey"] = "resource:" + b.ResourceID
	meta["content"] = "/api/resources/" + b.ResourceID + "/file"
	if b.AssetID != "" {
		meta["assetId"] = b.AssetID
	}
	if b.MimeType != "" {
		meta["mimeType"] = b.MimeType
	}
	if b.SizeBytes > 0 {
		meta["bytes"] = b.SizeBytes
	}
	if b.Width > 0 && b.Height > 0 {
		meta["width"] = b.Width
		meta["height"] = b.Height
	}
	if b.DurationMs > 0 {
		meta["durationMs"] = b.DurationMs
	}
	meta["status"] = "success"
	return nil
}

func computeAutoLayoutSlot(existing []map[string]any, width, height float64, afterID string) (float64, float64) {
	type rect struct{ x, y, w, h float64 }
	occupied := make([]rect, 0, len(existing))
	hintX, hintY := 120.0, 120.0
	foundAfter := false
	for _, n := range existing {
		pos, _ := n["position"].(map[string]any)
		x, _ := numVal(pos["x"])
		y, _ := numVal(pos["y"])
		w, okW := numVal(n["width"])
		if !okW || w <= 0 {
			w = 360
		}
		h, okH := numVal(n["height"])
		if !okH || h <= 0 {
			h = 240
		}
		occupied = append(occupied, rect{x: x, y: y, w: w, h: h})
		right := x + w + defaultPlacementGap
		if afterID != "" && strVal(n["id"]) == afterID {
			hintX, hintY = right, y
			foundAfter = true
		} else if !foundAfter && right > hintX {
			hintX, hintY = right, y
		}
	}
	overlaps := func(cx, cy float64) bool {
		for _, r := range occupied {
			if cx < r.x+r.w+24 && cx+width+24 > r.x && cy < r.y+r.h+24 && cy+height+24 > r.y {
				return true
			}
		}
		return false
	}
	for row := 0; row < 20; row++ {
		cy := hintY + float64(row)*(height+defaultPlacementGap)
		if !overlaps(hintX, cy) {
			return hintX, cy
		}
	}
	return hintX, hintY
}

func projectNodeReadFields(node map[string]any) {
	meta, _ := node["metadata"].(map[string]any)
	if meta == nil {
		return
	}
	nodeType := strings.TrimSpace(strVal(node["type"]))
	if nodeType == "text" || nodeType == "note" {
		if text, ok := meta["content"].(string); ok {
			node["content"] = text
		}
	} else if prompt := firstNonEmptyStr(strVal(meta["prompt"]), strVal(meta["composerContent"])); prompt != "" {
		node["content"] = prompt
	}
	if sk := strings.TrimSpace(strVal(meta["storageKey"])); strings.HasPrefix(sk, "resource:") {
		node["resourceId"] = strings.TrimPrefix(sk, "resource:")
	}
}
