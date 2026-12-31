package tools

import (
	"context"
	"errors"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/anchorcard"
)

func (r *Registry) executeQuery(ctx context.Context, execCtx *ExecContext, name string, args map[string]any) (map[string]any, bool, error) {
	snapshot := execCtx.ReadSnapshot
	if snapshot == nil {
		fresh, err := r.deps.canvas.GetProject(ctx, execCtx.UserID, execCtx.ProjectID)
		if err != nil {
			return classifyCanvasProjectError(ctx, err), false, nil
		}
		snapshot = &fresh
	}
	project := *snapshot
	switch name {
	case "get_canvas_summary":
		nodes := make([]map[string]any, 0, min(120, len(project.Nodes)))
		anchorIndex := make([]anchorcard.IndexEntry, 0, 8)
		for index, node := range project.Nodes {
			if index < 120 {
				nodes = append(nodes, nodeSummary(node))
			}
			if len(anchorIndex) < 40 {
				if entry, ok := anchorcard.BuildIndexEntry(node); ok {
					anchorIndex = append(anchorIndex, entry)
				}
			}
		}
		connections := project.Connections
		if len(connections) > 240 {
			connections = connections[:240]
		}
		resp := map[string]any{
			"ok":              true,
			"project":         map[string]any{"id": project.ID, "title": project.Title},
			"selectedNodeIds": execCtx.SelectedNodeIDs,
			"nodes":           nodes, "connections": connections,
		}
		if len(anchorIndex) > 0 {
			resp["anchorCardIndex"] = anchorIndex
		}
		return resp, false, nil
	case "get_selected_nodes":
		selected := map[string]bool{}
		for _, id := range execCtx.SelectedNodeIDs {
			selected[id] = true
		}
		nodes := []map[string]any{}
		for _, node := range project.Nodes {
			if selected[nodeIDOf(node)] {
				nodes = append(nodes, nodeDetailSummary(node))
			}
		}
		return map[string]any{"ok": true, "nodes": nodes}, false, nil
	case "query_canvas_nodes":
		nodeID := stringArg(args, "nodeId")
		keyword := strings.ToLower(stringArg(args, "keyword"))
		nodeType := stringArg(args, "type")
		page, _ := intArg(args, "page")
		if page < 1 {
			page = 1
		}
		pageSize, _ := intArg(args, "pageSize")
		if pageSize < 1 {
			pageSize = 20
		}
		if pageSize > 50 {
			pageSize = 50
		}
		filtered := []map[string]any{}
		for _, node := range project.Nodes {
			if nodeID != "" && nodeIDOf(node) != nodeID {
				continue
			}
			if nodeType != "" && nodeTypeOf(node) != nodeType {
				continue
			}
			if keyword != "" {
				content := ""
				switch nodeTypeOf(node) {
				case "text":
					content = stringValue(metadataOf(node)["content"])
				case "image", "panorama", "video", "audio":
					content = ""
				default:
					content = stringValue(metadataOf(node)["content"])
				}
				haystack := strings.ToLower(nodeTitleOf(node) + " " + content + " " + nodePrompt(node))
				if !strings.Contains(haystack, keyword) {
					continue
				}
			}
			filtered = append(filtered, node)
		}
		start := (page - 1) * pageSize
		items := []map[string]any{}
		if start < len(filtered) {
			end := min(start+pageSize, len(filtered))
			for _, node := range filtered[start:end] {
				metadata := metadataOf(node)
				items = append(items, map[string]any{
					"id": nodeIDOf(node), "type": nodeTypeOf(node), "title": nodeTitleOf(node),
					"status": stringValue(metadata["status"]), "groupId": stringValue(metadata["groupId"]),
				})
			}
		}
		return map[string]any{"ok": true, "items": items, "total": len(filtered), "page": page, "pageSize": pageSize}, false, nil
	case "get_node":
		node := findNode(project.Nodes, stringArg(args, "nodeId"))
		if node == nil {
			return nodeNotFound(stringArg(args, "nodeId")), false, nil
		}
		return map[string]any{"ok": true, "node": nodeDetailSummary(node)}, false, nil
	case "get_upstream_nodes", "get_downstream_nodes", "get_connected_nodes":
		nodeID := stringArg(args, "nodeId")
		if findNode(project.Nodes, nodeID) == nil {
			return nodeNotFound(nodeID), false, nil
		}
		ids := map[string]bool{}
		for _, connection := range project.Connections {
			fromID := stringValue(connection["fromNodeId"])
			toID := stringValue(connection["toNodeId"])
			switch name {
			case "get_upstream_nodes":
				if toID == nodeID {
					ids[fromID] = true
				}
			case "get_downstream_nodes":
				if fromID == nodeID {
					ids[toID] = true
				}
			default:
				if toID == nodeID {
					ids[fromID] = true
				}
				if fromID == nodeID {
					ids[toID] = true
				}
			}
		}
		nodes := []map[string]any{}
		for _, node := range project.Nodes {
			if ids[nodeIDOf(node)] {
				nodes = append(nodes, nodeSummary(node))
			}
		}
		return map[string]any{"ok": true, "nodes": nodes}, false, nil
	case "get_generation_config":
		if r.deps.catalog == nil {
			return map[string]any{
				"ok": false, "code": "catalog_unavailable", "message": "模型目录能力未配置",
				"errorClass": "upstream_failure", "retryable": false, "requiredAction": "report_to_user",
			}, false, nil
		}
		loaded, err := r.deps.catalog.GenerationConfig(ctx, execCtx.UserID, execCtx.Selection)
		if err != nil {
			return map[string]any{
				"ok": false, "code": "generation_config_failed", "message": err.Error(),
				"errorClass": "upstream_failure", "retryable": true, "requiredAction": "retry",
			}, false, nil
		}
		config := map[string]any{}
		for key, value := range loaded {
			config[key] = value
		}
		config["ok"] = true
		config["budgets"] = map[string]any{
			"maxCredits": execCtx.MaxCredits, "maxSteps": execCtx.MaxSteps,
			"maxGenerationTasks": execCtx.MaxGenerationTasks, "maxVideoSeconds": execCtx.MaxVideoSeconds,
		}
		return config, false, nil
	case "list_models":
		mode := stringArg(args, "mode")
		if r.deps.catalog == nil {
			return map[string]any{"ok": false, "code": "catalog_unavailable", "message": "模型目录能力未配置"}, false, nil
		}
		models, err := r.deps.catalog.ListMediaModels(ctx, execCtx.UserID, mode, stringArg(args, "query"), stringArg(args, "videoOperation"), stringListArg(args, "referenceNodeIds"))
		if err != nil {
			return map[string]any{"ok": false, "code": "catalog_error", "message": err.Error()}, false, nil
		}
		return map[string]any{"ok": true, "mode": mode, "models": models}, false, nil
	case "preflight_media":
		if r.deps.catalog == nil {
			return map[string]any{"ok": false, "code": "catalog_unavailable", "message": "模型能力预检未配置"}, false, nil
		}
		input := jsonCloneMap(args)
		sourceIDs := stringListArg(args, "sourceNodeIds")
		sourceTypes, missingID := preflightSourceTypesForNodes(project.Nodes, sourceIDs, stringValue(input["mode"]))
		if missingID != "" {
			return nodeNotFound(missingID), false, nil
		}
		input["sourceTypes"] = sourceTypes
		hasExplicitSize := stringArg(args, "size") != ""
		applyMediaDefaults(input, execCtx.Selection.Media[stringValue(input["mode"])])
		result, err := r.deps.catalog.PreflightMedia(ctx, execCtx.UserID, input)
		if err == nil && !hasExplicitSize && stringValue(input["size"]) != "" {
			if okValue, _ := result["ok"].(bool); !okValue && isOnlySizeCapabilityMismatch(result) {
				delete(input, "size")
				result, err = r.deps.catalog.PreflightMedia(ctx, execCtx.UserID, input)
			}
		}
		if err != nil {
			return map[string]any{"ok": false, "code": "preflight_failed", "message": err.Error()}, false, nil
		}
		return result, false, nil
	case "get_generation_task", "get_media_task_status":
		nodeID := stringArg(args, "nodeId")
		node := findNode(project.Nodes, nodeID)
		if node == nil {
			return nodeNotFound(nodeID), false, nil
		}
		taskID := taskIDFromNode(node)
		if taskID == "" && r.deps.media != nil {
			attempt := stringValue(metadataOf(node)["clientTaskId"])
			if attempt != "" {
				taskID, _ = r.deps.media.AgentMediaTaskID(ctx, execCtx.UserID, execCtx.ProjectID, nodeID, attempt)
			}
		}
		if taskID == "" {
			return map[string]any{"ok": false, "code": "task_not_found", "message": "节点没有可查询的生成任务"}, false, nil
		}
		if r.deps.media == nil {
			return map[string]any{"ok": false, "code": "media_unavailable", "message": "媒体任务查询能力未配置"}, false, nil
		}
		task, err := r.deps.media.GetTask(ctx, execCtx.UserID, taskID)
		if err != nil {
			return map[string]any{"ok": false, "code": "task_not_found", "message": err.Error()}, false, nil
		}
		result := map[string]any{
			"ok": true, "nodeId": nodeID, "taskId": task.TaskID, "status": task.Status,
			"stage": task.Stage, "progress": task.Progress, "canRecoverMedia": task.CanRecoverMedia,
			"result": task.Result, "taskFacts": task.TaskFacts, "billing": task.Billing,
			"error": task.Error,
		}
		mediaFields := extractMediaFields(task.Result, task.Text)
		if mediaURL := nonDataContent(stringValue(mediaFields["content"])); mediaURL != "" {
			result["mediaUrl"] = mediaURL
		}
		if assetID := stringValue(mediaFields["assetId"]); assetID != "" {
			result["assetId"] = assetID
		}
		return result, false, nil
	case "analyze_video":
		nodeID := stringArg(args, "nodeId")
		node := findNode(project.Nodes, nodeID)
		if node == nil {
			return nodeNotFound(nodeID), false, nil
		}
		if nodeTypeOf(node) != "video" {
			return map[string]any{"ok": false, "code": "invalid_node_type", "message": "analyze_video 只能分析视频节点"}, false, nil
		}
		if r.deps.video == nil {
			return map[string]any{"ok": false, "code": "video_analysis_unavailable", "message": "视频分析能力未配置"}, false, nil
		}
		detailed, _ := boolArg(args, "detailed")
		startMs, _ := intArg(args, "startMs")
		endMs, _ := intArg(args, "endMs")
		result, err := r.deps.video.AnalyzeVideo(ctx, agentdto.MediaAnalyzeRequest{
			UserID: execCtx.UserID, ProjectID: execCtx.ProjectID,
			RunID: execCtx.RunID, ConversationID: execCtx.ConversationID, CallID: execCtx.CallID,
			NodeID: nodeID, Question: stringArg(args, "question"), Selection: execCtx.Selection,
			Detailed: detailed, StartMs: startMs, EndMs: endMs,
			AgentTurnID: execCtx.AgentTurnID, MaxCredits: execCtx.MaxCredits,
		})
		if err != nil {
			return classifyVideoAnalysisAppError(ctx, err), false, nil
		}
		return result, false, nil
	default:
		return errorResult("unsupported_tool", "未实现查询工具 "+name), false, nil
	}
}

// classifyVideoAnalysisAppError 按上下文取消/超时与 *kernel.AppError 状态/业务码精确分类视频分析错误，
// 不再把全部业务或权限错误硬编码为 upstream_failure。
func classifyVideoAnalysisAppError(ctx context.Context, err error) map[string]any {
	if (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) || errors.Is(err, context.DeadlineExceeded) {
		return map[string]any{
			"ok": false, "code": "timeout", "message": "视频分析超时，请稍后重试",
			"errorClass": "timeout", "retryable": true, "requiredAction": "retry",
		}
	}
	if (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) || errors.Is(err, context.Canceled) {
		return map[string]any{
			"ok": false, "code": "cancelled", "message": "视频分析已取消",
			"errorClass": "cancelled", "retryable": false, "requiredAction": "report_to_user",
		}
	}
	var appErr *kernel.AppError
	if errors.As(err, &appErr) && appErr != nil {
		code := string(appErr.Reason)
		if strings.TrimSpace(code) == "" {
			code = "video_analysis_failed"
		}
		msg := kernel.FirstNonEmpty(strings.TrimSpace(appErr.Message), strings.TrimSpace(appErr.Error()), "视频分析失败")
		errorClass, requiredAction, retryable := "upstream_failure", "report_to_user", appErr.Retryable
		switch appErr.Reason {
		case kernel.ReasonAgentBudgetExceeded, kernel.ReasonInsufficientPoolCredits:
			errorClass, requiredAction, retryable = "admission_failure", "report_to_user", false
		default:
			switch appErr.Status {
			case 400, 422:
				errorClass, requiredAction, retryable = "invalid_arguments", "fix_arguments", false
			case 401, 403:
				errorClass, requiredAction, retryable = "permission_violation", "ask_user", false
			case 404:
				errorClass, requiredAction, retryable = "state_conflict", "reread_canvas", false
			case 409:
				errorClass, requiredAction, retryable = "state_conflict", "reread_canvas", true
			case 402:
				errorClass, requiredAction, retryable = "admission_failure", "report_to_user", false
			case 429:
				errorClass, requiredAction, retryable = "admission_failure", "retry", true
			case 408, 504:
				errorClass, requiredAction, retryable = "timeout", "retry", true
			default:
				if appErr.Status >= 500 && retryable {
					requiredAction = "retry"
				}
			}
		}
		return map[string]any{
			"ok": false, "code": code, "message": msg,
			"errorClass": errorClass, "retryable": retryable, "requiredAction": requiredAction,
		}
	}
	return map[string]any{
		"ok": false, "code": "video_analysis_failed", "message": err.Error(),
		"errorClass": "upstream_failure", "retryable": false, "requiredAction": "report_to_user",
	}
}

func nodeNotFound(nodeID string) map[string]any {
	return map[string]any{"ok": false, "code": "node_not_found", "message": "找不到节点 " + nodeID}
}
