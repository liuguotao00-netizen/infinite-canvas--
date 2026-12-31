package tools

import (
	"fmt"
	"strings"

	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/shared/canvascap"
	canvaslayout "mfncanvas/internal/shared/canvaslayout"
)

// canvasCenterFromProjectRaw 统一委托 agentservice.CanvasCenterFromProject，消除多轨视口逆变换。
func canvasCenterFromProjectRaw(project projectSnapshot) agentservice.Point {
	return agentservice.CanvasCenterFromProject(project.Raw, project.Nodes)
}

func (r *Registry) createGroup(execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	nodeIDs := stringListArg(args, "nodeIds")
	if len(nodeIDs) < 2 {
		return errorResult("invalid_arguments", "分组至少需要两个节点"), false, nil
	}
	title := stringArg(args, "title")
	return r.applyCanvasWrite(execCtx, func(project projectSnapshot) (writeOutcome, error) {
		children := make([]agentservice.LayoutNode, 0, len(nodeIDs))
		rawChildren := map[string]map[string]any{}
		for _, id := range nodeIDs {
			node := findNode(project.Nodes, id)
			if node == nil {
				return writeOutcome{result: nodeNotFound(id)}, nil
			}
			metadata := metadataOf(node)
			if nodeTypeOf(node) == "group" || stringValue(metadata["groupId"]) != "" {
				return writeOutcome{result: map[string]any{"ok": false, "code": "invalid_group", "message": "分组至少需要两个未分组的普通节点"}}, nil
			}
			rawChildren[id] = node
		}
		layout := layoutNodes(project.Nodes)
		byID := map[string]agentservice.LayoutNode{}
		for _, item := range layout {
			byID[item.ID] = item
		}
		for _, id := range nodeIDs {
			children = append(children, byID[id])
		}
		x, y, width, height, ok := agentservice.GroupBounds(children)
		if !ok {
			return writeOutcome{result: map[string]any{"ok": false, "code": "invalid_group", "message": "无法计算分组范围"}}, nil
		}
		if err := validateNodeGeometry(x, y, width, height); err != nil {
			return writeOutcome{}, err
		}
		groupId := newID("group")
		if title == "" {
			title = "组"
		}
		if groupDesc, hasGroup := canvascap.BuiltinRegistry().Resolve("group"); hasGroup {
			if err := groupDesc.ValidatePatch(map[string]any{"title": title}); err != nil {
				return writeOutcome{}, err
			}
		}
		group := map[string]any{
			"id": groupId, "type": "group", "title": title,
			"position": map[string]any{"x": x, "y": y}, "width": width, "height": height,
			"metadata": map[string]any{"status": "idle"},
		}
		ops := []map[string]any{{"type": "create_node", "node": group}}
		for _, id := range nodeIDs {
			metadata := metadataOf(rawChildren[id])
			beforeGroup := existingValue(metadata, "groupId")
			ops = append(ops, map[string]any{
				"type": "patch_node", "id": id,
				"patch":  map[string]any{"metadata.groupId": groupId},
				"before": map[string]any{"metadata.groupId": beforeGroup},
			})
		}
		return writeOutcome{
			ops:     ops,
			result:  map[string]any{"ok": true, "groupId": groupId, "nodeIds": nodeIDs, "node": nodeSummary(group)},
			nodeIDs: append([]string{groupId}, nodeIDs...),
		}, nil
	})
}

func hiddenGroupMemberIDs(nodes []map[string]any) map[string]bool {
	hiddenGroups := make(map[string]bool)
	for _, node := range nodes {
		if nodeTypeOf(node) != "group" {
			continue
		}
		meta := metadataOf(node)
		collapsed, _ := meta["collapsed"].(bool)
		if collapsed || strings.EqualFold(stringValue(meta["groupKind"]), "stack") {
			if id := nodeIDOf(node); id != "" {
				hiddenGroups[id] = true
			}
		}
	}
	if len(hiddenGroups) == 0 {
		return nil
	}
	hiddenMembers := make(map[string]bool)
	for _, node := range nodes {
		if nodeTypeOf(node) == "group" {
			continue
		}
		groupID := stringValue(metadataOf(node)["groupId"])
		if groupID != "" && hiddenGroups[groupID] {
			if id := nodeIDOf(node); id != "" {
				hiddenMembers[id] = true
			}
		}
	}
	return hiddenMembers
}

func (r *Registry) arrangeNodes(execCtx *ExecContext, args map[string]any) (map[string]any, bool, error) {
	requestedIDs := stringListArg(args, "nodeIds")
	mode := canvaslayout.NormalizeMode(stringArg(args, "mode"))
	return r.applyCanvasWrite(execCtx, func(project projectSnapshot) (writeOutcome, error) {
		for _, id := range requestedIDs {
			if findNode(project.Nodes, id) == nil {
				return writeOutcome{result: nodeNotFound(id)}, nil
			}
		}
		// 过滤处于 Stack 堆叠容器或折叠 Group（collapsed=true）内部的隐藏子节点，仅对顶层可见节点重排坐标。
		hiddenMembers := hiddenGroupMemberIDs(project.Nodes)
		effectiveRequestedIDs := requestedIDs
		if len(requestedIDs) > 0 && len(hiddenMembers) > 0 {
			filtered := make([]string, 0, len(requestedIDs))
			for _, id := range requestedIDs {
				if !hiddenMembers[id] {
					filtered = append(filtered, id)
				}
			}
			if len(filtered) < 2 {
				return writeOutcome{result: map[string]any{"ok": true, "mode": string(mode), "arrangedNodeIds": []string{}}}, nil
			}
			effectiveRequestedIDs = filtered
		}
		rawNodes := layoutNodes(project.Nodes)
		nodes := make([]canvaslayout.Node, 0, len(rawNodes))
		for _, n := range rawNodes {
			if hiddenMembers[n.ID] {
				continue
			}
			nodes = append(nodes, canvaslayout.Node{
				ID:        n.ID,
				Type:      n.Type,
				X:         n.X,
				Y:         n.Y,
				Width:     n.Width,
				Height:    n.Height,
				Locked:    n.Locked,
				GroupID:   n.GroupID,
				BatchRoot: n.BatchRoot,
			})
		}
		edges := make([]canvaslayout.Edge, 0, len(project.Connections))
		for _, conn := range project.Connections {
			fromID := stringValue(conn["fromNodeId"])
			toID := stringValue(conn["toNodeId"])
			if fromID != "" && toID != "" && !hiddenMembers[fromID] && !hiddenMembers[toID] {
				edges = append(edges, canvaslayout.Edge{From: fromID, To: toID})
			}
		}
		changes := canvaslayout.Arrange(nodes, edges, effectiveRequestedIDs, mode)
		if len(changes) == 0 {
			return writeOutcome{result: map[string]any{"ok": true, "mode": string(mode), "arrangedNodeIds": []string{}}}, nil
		}
		ops := make([]map[string]any, 0, len(changes))
		changedIDs := make([]string, 0, len(changes))
		for _, change := range changes {
			node := findNode(project.Nodes, change.NodeID)
			if node == nil {
				continue
			}
			if err := canvascap.ValidateFiniteLimit(change.X, canvascap.MaxNodeCoordLimit, false); err != nil {
				return writeOutcome{}, fmt.Errorf("整理节点 %s 水平坐标超限: %w", change.NodeID, err)
			}
			if err := canvascap.ValidateFiniteLimit(change.Y, canvascap.MaxNodeCoordLimit, false); err != nil {
				return writeOutcome{}, fmt.Errorf("整理节点 %s 垂直坐标超限: %w", change.NodeID, err)
			}
			x, y := nodePosition(node)
			ops = append(ops, map[string]any{
				"type": "patch_node", "id": change.NodeID,
				"patch":  map[string]any{"position.x": change.X, "position.y": change.Y},
				"before": map[string]any{"position.x": x, "position.y": y},
			})
			changedIDs = append(changedIDs, change.NodeID)
		}
		return writeOutcome{
			ops:     ops,
			result:  map[string]any{"ok": true, "mode": string(mode), "arrangedNodeIds": changedIDs},
			nodeIDs: changedIDs,
		}, nil
	})
}
