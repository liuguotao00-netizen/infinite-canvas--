package mediabatch

import (
	"context"
	"fmt"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/canvascap"
)

// MaterializeOnActivate 在批次正式获批激活时（auto 模式即刻或 request_approval 用户点击批准时），
// 一次性为省略了 nodeId 的条目在画布上按源锚点防重叠创建 idle 占位节点、入边连线、干净 generationSpec(TextInputMode="prompt-only")，
// 并在传入非空 groupTitle 且本批涉及 >= 2 个未分组媒体节点时自动创建 type="group" 编组容器并绑定 metadata.groupId。
// 重入激活幂等防重：若画布已存在目标 nodeId / 连线 / groupId 则自动跳过重复创建。
func (s *Service) MaterializeOnActivate(ctx context.Context, batch *agentmodel.MediaBatch) (*agentdto.CanvasChangedPayload, error) {
	if s.canvas == nil || batch == nil {
		return nil, nil
	}
	items, err := DecodeItems(batch.ItemsJSON)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	groupTitle := ""
	needCreateAny := false
	for i := range items {
		if items[i].CreateNode {
			needCreateAny = true
		}
		if groupTitle == "" && strings.TrimSpace(items[i].GroupTitle) != "" {
			groupTitle = strings.TrimSpace(items[i].GroupTitle)
		}
	}
	if !needCreateAny && groupTitle == "" {
		return nil, nil
	}
	if groupTitle != "" {
		if groupDesc, ok := canvascap.BuiltinRegistry().Resolve("group"); ok {
			if valErr := groupDesc.ValidatePatch(map[string]any{"title": groupTitle}); valErr != nil {
				return nil, kernel.BadRequest(valErr.Error())
			}
		}
	}

	for attempt := 0; attempt < 3; attempt++ {
		project, getErr := s.canvas.GetProject(ctx, batch.UserID, batch.ProjectID)
		if getErr != nil {
			return nil, getErr
		}
		ops, touchedNodeIDs, buildErr := buildBatchMaterializeOperations(batch, items, groupTitle, project)
		if buildErr != nil {
			return nil, buildErr
		}
		if len(ops) == 0 {
			return nil, nil
		}
		mutationID := fmt.Sprintf("mb-activate-%s-%d", batch.ID, project.Revision)
		applyRes, applyErr := s.canvas.ApplyOperations(ctx, batch.UserID, batch.ProjectID, mutationID, project.Revision, ops)
		if applyErr != nil {
			if attempt < 2 {
				continue
			}
			return nil, applyErr
		}
		return &agentdto.CanvasChangedPayload{
			ProjectID:    batch.ProjectID,
			Revision:     applyRes.Revision,
			BaseRevision: project.Revision,
			MutationID:   kernel.FirstNonEmpty(applyRes.MutationID, mutationID),
			Source:       "agent",
			NodeIDs:      touchedNodeIDs,
			Operations:   ops,
		}, nil
	}
	return nil, nil
}

func buildBatchMaterializeOperations(
	batch *agentmodel.MediaBatch,
	items []BatchItem,
	groupTitle string,
	project agentdto.CanvasProjectSnapshot,
) ([]map[string]any, []string, error) {
	nodeByID := make(map[string]map[string]any, len(project.Nodes)+len(items)+1)
	layoutNodes := make([]agentservice.LayoutNode, 0, len(project.Nodes)+len(items))
	for _, n := range project.Nodes {
		id := stringVal(n["id"])
		if id == "" {
			continue
		}
		nodeByID[id] = n
		layoutNodes = append(layoutNodes, toLayoutNode(n))
	}
	existingEdges := make(map[string]bool, len(project.Connections))
	for _, conn := range project.Connections {
		fromID, toID := stringVal(conn["fromNodeId"]), stringVal(conn["toNodeId"])
		if fromID != "" && toID != "" {
			existingEdges[fromID+"->"+toID] = true
		}
	}

	canvasCenter := agentservice.CanvasCenterFromProject(project.Raw, project.Nodes)
	sizeSpec := agentservice.NodeSize(batch.Mode)
	ops := make([]map[string]any, 0, len(items)*2+2)
	touchedIDs := make([]string, 0, len(items)*2+2)
	createdNodeMap := make(map[string]map[string]any, len(items))
	groupCandidates := make([]string, 0, len(items))
	seenCandidate := make(map[string]bool, len(items))

	for i := range items {
		it := &items[i]
		existingNode, alreadyExists := nodeByID[it.NodeID]
		if it.CreateNode && !alreadyExists {
			for _, srcID := range it.SourceNodeIDs {
				if nodeByID[srcID] == nil {
					return nil, nil, kernel.BadRequest("来源节点不存在：" + srcID)
				}
			}
			center := agentservice.NextNodeCenter(layoutNodes, it.SourceNodeIDs, batch.Mode, &sizeSpec, canvasCenter)
			left, top := center.X-sizeSpec.Width/2, center.Y-sizeSpec.Height/2
			if err := validateBatchNodeGeometry(left, top, sizeSpec.Width, sizeSpec.Height); err != nil {
				return nil, nil, err
			}
			title := strings.TrimSpace(it.Title)
			if title == "" {
				title = defaultBatchItemTitle(batch.Mode, it.Index, it.Prompt)
			}
			meta := agentservice.BuildMediaPlaceholderMetadata(batch.Mode, it.Prompt, CleanMediaOptions(it.Options), it.Selection, nodeByID, it.SourceNodeIDs, len(it.ReferenceImages) > 0)
			newNode := map[string]any{
				"id":       it.NodeID,
				"type":     batch.Mode,
				"title":    title,
				"position": map[string]any{"x": left, "y": top},
				"width":    sizeSpec.Width,
				"height":   sizeSpec.Height,
				"metadata": meta,
			}
			ops = append(ops, map[string]any{
				"type": "create_node",
				"node": newNode,
			})
			nodeByID[it.NodeID] = newNode
			createdNodeMap[it.NodeID] = newNode
			layoutNodes = append(layoutNodes, agentservice.LayoutNode{
				ID:     it.NodeID,
				Type:   batch.Mode,
				X:      left,
				Y:      top,
				Width:  sizeSpec.Width,
				Height: sizeSpec.Height,
			})
			touchedIDs = append(touchedIDs, it.NodeID)
			existingNode = newNode
		}

		if it.CreateNode && existingNode != nil {
			for _, srcID := range it.SourceNodeIDs {
				if srcID == "" || nodeByID[srcID] == nil {
					continue
				}
				edgeKey := srcID + "->" + it.NodeID
				if existingEdges[edgeKey] {
					continue
				}
				existingEdges[edgeKey] = true
				connID := "conn-" + sha256Hex(fmt.Sprintf("%s:%s->%s", batch.ID, srcID, it.NodeID))[:12]
				ops = append(ops, map[string]any{
					"type": "create_connection",
					"connection": map[string]any{
						"id":         connID,
						"fromNodeId": srcID,
						"toNodeId":   it.NodeID,
					},
				})
				touchedIDs = append(touchedIDs, connID)
			}
		}

		if existingNode != nil && !seenCandidate[it.NodeID] {
			nType := strings.ToLower(stringVal(existingNode["type"]))
			if nType != "group" && nodeMetaString(existingNode, "groupId") == "" {
				seenCandidate[it.NodeID] = true
				groupCandidates = append(groupCandidates, it.NodeID)
			}
		}
	}

	// 自动建组：顶层传了非空 groupTitle 且本批涉及 >= 2 个未分组媒体节点时自动创建编组容器并设置 metadata.groupId。
	if groupTitle != "" && len(groupCandidates) >= 2 {
		groupID := "group-batch-" + sha256Hex(batch.ID + ":group")[:12]
		if nodeByID[groupID] == nil {
			layoutByID := make(map[string]agentservice.LayoutNode, len(layoutNodes))
			for _, ln := range layoutNodes {
				layoutByID[ln.ID] = ln
			}
			children := make([]agentservice.LayoutNode, 0, len(groupCandidates))
			for _, cid := range groupCandidates {
				if ln, ok := layoutByID[cid]; ok {
					children = append(children, ln)
				}
			}
			if gx, gy, gw, gh, ok := agentservice.GroupBounds(children); ok {
				if err := validateBatchNodeGeometry(gx, gy, gw, gh); err != nil {
					return nil, nil, err
				}
				groupNode := map[string]any{
					"id":       groupID,
					"type":     "group",
					"title":    groupTitle,
					"position": map[string]any{"x": gx, "y": gy},
					"width":    gw,
					"height":   gh,
					"metadata": map[string]any{"status": "idle"},
				}
				ops = append(ops, map[string]any{
					"type": "create_node",
					"node": groupNode,
				})
				touchedIDs = append(touchedIDs, groupID)
				for _, cid := range groupCandidates {
					if created, isNew := createdNodeMap[cid]; isNew {
						if meta, ok := created["metadata"].(map[string]any); ok {
							meta["groupId"] = groupID
						}
						continue
					}
					rawNode := nodeByID[cid]
					origMeta := nodeMeta(rawNode)
					ops = append(ops, map[string]any{
						"type":   "patch_node",
						"id":     cid,
						"before": map[string]any{"metadata.groupId": existingMetaVal(origMeta, "groupId")},
						"patch":  map[string]any{"metadata.groupId": groupID},
					})
				}
			}
		}
	}
	return ops, touchedIDs, nil
}

func validateBatchNodeGeometry(x, y, width, height float64) error {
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
