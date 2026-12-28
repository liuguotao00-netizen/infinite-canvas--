package tools

import (
	"fmt"

	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/canvascap"
)

func validateNodeGeometry(x, y, width, height float64) error {
	if err := canvascap.ValidateFiniteLimit(x, canvascap.MaxNodeCoordLimit, false); err != nil {
		return fmt.Errorf("节点水平坐标无效: %w", err)
	}
	if err := canvascap.ValidateFiniteLimit(y, canvascap.MaxNodeCoordLimit, false); err != nil {
		return fmt.Errorf("节点垂直坐标无效: %w", err)
	}
	if err := canvascap.ValidateFiniteLimit(width, canvascap.MaxNodeCoordLimit, true); err != nil {
		return fmt.Errorf("节点宽度无效: %w", err)
	}
	if err := canvascap.ValidateFiniteLimit(height, canvascap.MaxNodeCoordLimit, true); err != nil {
		return fmt.Errorf("节点高度无效: %w", err)
	}
	return nil
}

func (r *Registry) createTextNode(execCtx *ExecContext, name string, args map[string]any) (map[string]any, bool, error) {
	title := stringArg(args, "title")
	content := stringArg(args, "content")
	projectTitle := stringArg(args, "projectTitle")
	if content == "" {
		return errorResult("invalid_arguments", "content 不能为空"), false, nil
	}
	if title == "" {
		title = kernel.FirstNonBlankRaw(kernel.TruncateRunes(content, 32), "文本")
	}
	reg := canvascap.BuiltinRegistry()
	textDesc, ok := reg.Resolve("text")
	if !ok {
		return errorResult("invalid_node_type", "不支持的节点类型 text"), false, nil
	}
	if err := textDesc.ValidatePatch(map[string]any{"title": title, "metadata.content": content}); err != nil {
		return errorResult("invalid_arguments", err.Error()), false, nil
	}
	sourceIDs := stringListArg(args, "sourceNodeIds")
	var response map[string]any
	var pendingRename string
	result, _, err := r.applyCanvasWrite(execCtx, func(project projectSnapshot) (writeOutcome, error) {
		var sizeOverride *agentservice.Size
		if name == "create_primary_script_node" {
			sizeOverride = &agentservice.Size{Width: 550, Height: 600}
		}
		center := agentservice.NextNodeCenter(layoutNodes(project.Nodes), sourceIDs, "text", sizeOverride, canvasCenterFromProjectRaw(project))
		size := agentservice.NodeSize("text")
		if sizeOverride != nil {
			size = *sizeOverride
		}
		posX := center.X - size.Width/2
		posY := center.Y - size.Height/2
		if err := validateNodeGeometry(posX, posY, size.Width, size.Height); err != nil {
			return writeOutcome{}, err
		}
		nodeID := newID("text")
		metadata := map[string]any{
			"content": content, "prompt": content, "status": "success", "fontSize": 14,
		}
		node := map[string]any{
			"id": nodeID, "type": "text", "title": title,
			"position": map[string]any{"x": posX, "y": posY},
			"width":    size.Width, "height": size.Height, "metadata": metadata,
		}
		for _, id := range sourceIDs {
			src := findNode(project.Nodes, id)
			if src == nil {
				return writeOutcome{}, fmt.Errorf("找不到节点 %s", id)
			}
			if err := reg.ValidateConnection(src, node); err != nil {
				return writeOutcome{}, err
			}
		}
		ops := []map[string]any{{"type": "create_node", "node": node}}
		connectionIDs := []string{}
		for _, sourceID := range sourceIDs {
			connectionID := newID("conn")
			connectionIDs = append(connectionIDs, connectionID)
			ops = append(ops, map[string]any{
				"type":       "create_connection",
				"connection": map[string]any{"id": connectionID, "fromNodeId": sourceID, "toNodeId": nodeID},
			})
		}
		response = map[string]any{
			"ok": true, "nodeId": nodeID, "connectionIds": connectionIDs, "node": nodeSummary(node),
		}
		if name == "create_primary_script_node" && projectTitle != "" {
			if autoTitle, _ := project.Raw["autoTitlePending"].(bool); autoTitle {
				pendingRename = projectTitle
			}
		}
		return writeOutcome{ops: ops, result: response, nodeIDs: append([]string{nodeID}, connectionIDs...), renameTo: pendingRename}, nil
	})
	if err != nil {
		return nil, false, err
	}
	if result == nil {
		return result, false, nil
	}
	if pendingRename != "" {
		if execCtx.Preview != nil || execCtx.batch != nil {
			result["renameTo"] = pendingRename
		}
	}
	return result, false, nil
}

func (r *Registry) updateTextNode(execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	nodeID := stringArg(args, "nodeId")
	title := stringArg(args, "title")
	content := stringArg(args, "content")
	if title == "" && content == "" {
		return errorResult("invalid_arguments", "title 与 content 至少提供一个"), false, nil
	}
	reg := canvascap.BuiltinRegistry()
	return r.applyCanvasWrite(execCtx, func(project projectSnapshot) (writeOutcome, error) {
		node := findNode(project.Nodes, nodeID)
		if node == nil {
			return writeOutcome{result: nodeNotFound(nodeID)}, nil
		}
		if nodeTypeOf(node) != "text" {
			return writeOutcome{result: map[string]any{"ok": false, "code": "invalid_node_type", "message": "只能用 update_text_node 修改文本节点"}}, nil
		}
		desc, ok := reg.ResolveMapNode(node)
		if !ok {
			return writeOutcome{result: map[string]any{"ok": false, "code": "invalid_node_type", "message": "不支持的节点类型"}}, nil
		}
		// 通过权威能力描述器校验声明式补丁：自动拦截 workflowKind=character 角色卡变体正文改写与超限字段。
		checkPatch := map[string]any{}
		if title != "" {
			checkPatch["title"] = title
		}
		if content != "" {
			checkPatch["metadata.content"] = content
		}
		if err := desc.ValidatePatch(checkPatch); err != nil {
			if desc.Variant != nil && desc.Variant.WorkflowKind == "character" && content != "" {
				return writeOutcome{result: errorResult("protected_node_variant", "角色卡节点受结构保护，禁止通过 update_text_node 改写正文内容")}, nil
			}
			return writeOutcome{result: errorResult("invalid_arguments", err.Error())}, nil
		}
		patch := map[string]any{}
		before := map[string]any{}
		if title != "" {
			patch["title"] = title
			before["title"] = nodeTitleOf(node)
		}
		metadata := metadataOf(node)
		if content != "" {
			patch["metadata.content"] = content
			patch["metadata.prompt"] = content
			patch["metadata.status"] = "success"
			patch["metadata.richText"] = nil
			patch["metadata.errorDetails"] = nil
			before["metadata.content"] = existingValue(metadata, "content")
			before["metadata.prompt"] = existingValue(metadata, "prompt")
			before["metadata.status"] = existingValue(metadata, "status")
			before["metadata.richText"] = existingValue(metadata, "richText")
			before["metadata.errorDetails"] = existingValue(metadata, "errorDetails")
		}
		nextNode := cloneObject(node)
		if title != "" {
			nextNode["title"] = title
		}
		nextMetadata := metadataOf(nextNode)
		if content != "" {
			nextMetadata["content"] = content
			nextMetadata["prompt"] = content
			nextMetadata["status"] = "success"
			delete(nextMetadata, "richText")
			delete(nextMetadata, "errorDetails")
		}
		nextNode["metadata"] = nextMetadata
		return writeOutcome{
			ops:     []map[string]any{{"type": "patch_node", "id": nodeID, "patch": patch, "before": before}},
			result:  map[string]any{"ok": true, "nodeId": nodeID, "node": nodeSummary(nextNode)},
			nodeIDs: []string{nodeID},
		}, nil
	})
}

func (r *Registry) updateNode(execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	nodeID := stringArg(args, "nodeId")
	title := stringArg(args, "title")
	if title == "" {
		return errorResult("invalid_arguments", "title 不能为空"), false, nil
	}
	reg := canvascap.BuiltinRegistry()
	return r.applyCanvasWrite(execCtx, func(project projectSnapshot) (writeOutcome, error) {
		node := findNode(project.Nodes, nodeID)
		if node == nil {
			return writeOutcome{result: nodeNotFound(nodeID)}, nil
		}
		desc, ok := reg.ResolveMapNode(node)
		if !ok {
			return writeOutcome{result: map[string]any{"ok": false, "code": "invalid_node_type", "message": "不支持的节点类型 " + nodeTypeOf(node)}}, nil
		}
		if err := desc.ValidatePatch(map[string]any{"title": title}); err != nil {
			return writeOutcome{result: errorResult("invalid_arguments", err.Error())}, nil
		}
		nextNode := cloneObject(node)
		nextNode["title"] = title
		return writeOutcome{
			ops: []map[string]any{{
				"type": "patch_node", "id": nodeID,
				"patch": map[string]any{"title": title}, "before": map[string]any{"title": nodeTitleOf(node)},
			}},
			result:  map[string]any{"ok": true, "nodeId": nodeID, "node": nodeSummary(nextNode)},
			nodeIDs: []string{nodeID},
		}, nil
	})
}

func (r *Registry) deleteNode(execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	nodeID := stringArg(args, "nodeId")
	return r.applyCanvasWrite(execCtx, func(project projectSnapshot) (writeOutcome, error) {
		node := findNode(project.Nodes, nodeID)
		if node == nil {
			return writeOutcome{result: nodeNotFound(nodeID)}, nil
		}
		ops := []map[string]any{}
		for _, edge := range project.Connections {
			if edge["fromNodeId"] == nodeID || edge["toNodeId"] == nodeID {
				ops = append(ops, map[string]any{"type": "remove_connection", "id": edge["id"], "expected": edge})
			}
		}
		ops = append(ops, map[string]any{"type": "remove_node", "id": nodeID, "expected": node})
		return writeOutcome{
			ops:     ops,
			result:  map[string]any{"ok": true, "deletedNodeIds": []string{nodeID}},
			nodeIDs: []string{nodeID},
		}, nil
	})
}

func (r *Registry) createConnection(execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	fromNodeID := stringArg(args, "fromNodeId")
	toNodeID := stringArg(args, "toNodeId")
	reg := canvascap.BuiltinRegistry()
	return r.applyCanvasWrite(execCtx, func(project projectSnapshot) (writeOutcome, error) {
		fromNode := findNode(project.Nodes, fromNodeID)
		if fromNode == nil {
			return writeOutcome{result: nodeNotFound(fromNodeID)}, nil
		}
		toNode := findNode(project.Nodes, toNodeID)
		if toNode == nil {
			return writeOutcome{result: nodeNotFound(toNodeID)}, nil
		}
		if fromNodeID == toNodeID {
			return writeOutcome{result: map[string]any{"ok": false, "code": "self_connection", "message": "不能连接节点自身"}}, nil
		}
		if err := reg.ValidateConnection(fromNode, toNode); err != nil {
			return writeOutcome{result: map[string]any{"ok": false, "code": "invalid_connection", "message": err.Error()}}, nil
		}
		for _, conn := range project.Connections {
			if stringValue(conn["fromNodeId"]) == fromNodeID && stringValue(conn["toNodeId"]) == toNodeID {
				return writeOutcome{result: map[string]any{"ok": true, "connectionId": stringValue(conn["id"]), "alreadyExists": true}}, nil
			}
		}
		connectionID := newID("conn")
		return writeOutcome{
			ops: []map[string]any{{
				"type":       "create_connection",
				"connection": map[string]any{"id": connectionID, "fromNodeId": fromNodeID, "toNodeId": toNodeID},
			}},
			result:  map[string]any{"ok": true, "connectionId": connectionID},
			nodeIDs: []string{connectionID},
		}, nil
	})
}

func (r *Registry) deleteConnection(execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	connectionID := stringArg(args, "connectionId")
	return r.applyCanvasWrite(execCtx, func(project projectSnapshot) (writeOutcome, error) {
		connection := findConnection(project.Connections, connectionID)
		if connection == nil {
			return writeOutcome{result: map[string]any{"ok": false, "code": "connection_not_found", "message": "找不到连线 " + connectionID}}, nil
		}
		return writeOutcome{
			ops:     []map[string]any{{"type": "remove_connection", "id": connectionID, "expected": connection}},
			result:  map[string]any{"ok": true, "deletedConnectionId": connectionID},
			nodeIDs: []string{connectionID},
		}, nil
	})
}
