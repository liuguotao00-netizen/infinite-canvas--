package tools

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// isReuseMediaTransientMetadataKey 识别除核心必清字段外其余需要随旧运行态一并清除的节点瞬态键（与画布运行态瞬态键保持一致）。
func isReuseMediaTransientMetadataKey(key string) bool {
	switch key {
	case "fileUploadProgress", "startedAt", "fileUpload",
		"taskStatus", "taskError", "taskErrorCode", "taskProgress",
		"taskStage", "taskMediaStage", "taskCanRecoverMedia", "taskProvider",
		"taskStartedAt", "taskCompletedAt", "taskDurationMs", "taskOfficialStatus",
		"taskReceiptRecorded", "taskCreatedAt", "taskClientOperationId",
		"retryOf", "attemptGroupId", "error",
		"generationErrorCode", "generationOutputCount", "generationEffectKeys",
		"failedPromptFingerprint", "resourceReloadAvailable", "agentGenerationContinuation",
		"outputIndex", "videoDraftProviderTaskId", "videoDraftRouteId":
		return true
	default:
		return false
	}
}

// reuseMediaNodeClearKeys 返回复用媒体节点时待清空的全部 metadata 键（核心必清清单 + 节点上残留的运行态瞬态键）。
func reuseMediaNodeClearKeys(existingMeta map[string]any) []string {
	baseKeys := [...]string{
		"taskId", "errorDetails", "assetId", "storageKey", "mimeType",
		"naturalWidth", "naturalHeight", "bytes", "durationMs", "progress",
		"taskFacts", "billing", "taskUpdatedAt",
		"videoDraft", "videoDraftStage", "videoDraftSourceTaskId",
		"videoDraftResolution", "videoDraftError", "videoDraftReferenceOnly",
		"generationFailure", "deliveryReceipt", "inputSnapshot", "taskBackend",
	}
	keys := make([]string, 0, len(baseKeys)+8)
	seen := make(map[string]struct{}, len(baseKeys)+8)
	for _, key := range baseKeys {
		keys = append(keys, key)
		seen[key] = struct{}{}
	}
	var extra []string
	for key := range existingMeta {
		if _, exists := seen[key]; exists {
			continue
		}
		if isReuseMediaTransientMetadataKey(key) {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	return append(keys, extra...)
}

// applyImageMediaMetadata 将图像生成调用的显式覆盖参数写入节点 metadata。
func applyImageMediaMetadata(metadata, args map[string]any) {
	if value, ok := intArg(args, "count"); ok && value > 0 {
		metadata["count"] = value
	}
}

// executeMedia 统一编排图像（生成/编辑）、视频与音频的预检、画布节点占位与提交。
func (r *Registry) executeMedia(execCtx *ExecContext, name string, args map[string]any) (map[string]any, bool, error) {
	if r.deps.media == nil {
		return map[string]any{"ok": false, "code": "media_unavailable", "message": "媒体生成能力未配置"}, false, nil
	}
	mode := "image"
	targetType := "image"
	taskType := "canvas_image"
	switch name {
	case "generate_video":
		mode, targetType, taskType = "video", "video", "canvas_video"
	case "generate_audio":
		mode, targetType, taskType = "audio", "audio", "canvas_audio"
	}
	prompt := stringArg(args, "prompt")
	if prompt == "" {
		return errorResult("invalid_arguments", "prompt 不能为空"), false, nil
	}
	sourceIDs := stringListArg(args, "sourceNodeIds")
	if sourceIDs == nil {
		sourceIDs = []string{}
	}
	selection := agentdto.ModelSelection{
		LogicalModelID: stringArg(args, "logicalModelId"),
		ChannelID:      stringArg(args, "channelId"),
		ModelKey:       stringArg(args, "modelKey"),
	}
	if (selection.ChannelID == "") != (selection.ModelKey == "") {
		return errorResult("invalid_model_selection", "channelId 与 modelKey 必须同时提供"), false, nil
	}
	if selection.LogicalModelID != "" && (selection.ChannelID != "" || selection.ModelKey != "") {
		return errorResult("invalid_model_selection", "logicalModelId 与 channelId/modelKey 不能同时提供"), false, nil
	}

	project, err := r.deps.canvas.GetProject(execCtx.Ctx, execCtx.UserID, execCtx.ProjectID)
	if err != nil {
		return classifyCanvasProjectError(execCtx.Ctx, err), false, nil
	}
	reuseNodeID := stringArg(args, "nodeId")
	var reusableNode map[string]any
	if reuseNodeID != "" {
		reusableNode = findNode(project.Nodes, reuseNodeID)
		if reusableNode == nil {
			return nodeNotFound(reuseNodeID), false, nil
		}
		if nodeTypeOf(reusableNode) != targetType {
			return errorResult("invalid_arguments", fmt.Sprintf("节点 %s 类型为 %s，不能用于 %s", reuseNodeID, nodeTypeOf(reusableNode), name)), false, nil
		}
		existingMeta := metadataOf(reusableNode)
		existingStatus := stringValue(existingMeta["status"])
		existingTaskID := stringValue(existingMeta["taskId"])
		if existingStatus == "loading" {
			if attempt := stringValue(existingMeta["clientTaskId"]); strings.HasPrefix(attempt, "agent-") {
				return r.ReconcileMedia(execCtx, reuseNodeID, attempt, existingTaskID)
			}
			return map[string]any{
				"ok": true, "submitted": false, "inProgress": true, "reused": true,
				"nodeId": reuseNodeID, "createdNodeIds": []string{}, "type": targetType,
				"status": "loading", "taskId": existingTaskID,
				"message": "该节点已有生成任务正在进行，未重复提交",
				"node": map[string]any{
					"id": reuseNodeID, "type": targetType, "title": nodeTitleOf(reusableNode),
					"status": "loading", "taskId": existingTaskID, "node": nodeSummary(reusableNode),
				},
			}, false, nil
		}
		if existingStatus == "success" && (stringValue(existingMeta["content"]) != "" || stringValue(existingMeta["assetId"]) != "") {
			result := map[string]any{
				"ok": true, "submitted": false, "reused": true, "completed": true,
				"nodeId": reuseNodeID, "createdNodeIds": []string{}, "type": targetType,
				"status": "success", "taskId": existingTaskID,
				"message": "该节点已有生成结果，未重复提交",
				"node": map[string]any{
					"id": reuseNodeID, "type": targetType, "title": nodeTitleOf(reusableNode),
					"status": "success", "taskId": existingTaskID, "node": nodeSummary(reusableNode),
				},
			}
			for _, key := range []string{"content", "storageKey", "mimeType", "bytes", "naturalWidth", "naturalHeight", "durationMs", "model"} {
				if value, exists := existingMeta[key]; exists && value != nil {
					result[key] = value
				}
			}
			return result, false, nil
		}
		if locked, _ := existingMeta["locked"].(bool); locked {
			return map[string]any{
				"ok": false, "code": "node_locked", "submitted": false, "retryable": false, "requiredAction": "report_to_user",
				"nodeId": reuseNodeID, "message": "节点已锁定，请先解锁后再生成",
			}, false, nil
		}
		if len(sourceIDs) == 0 {
			for _, connection := range project.Connections {
				if stringValue(connection["toNodeId"]) == reuseNodeID {
					if fromID := stringValue(connection["fromNodeId"]); fromID != "" {
						sourceIDs = append(sourceIDs, fromID)
					}
				}
			}
			sourceIDs = uniqueStrings(sourceIDs)
		}
	}
	if execCtx.ReadOnlyReuseOnly {
		return stateConflictResult("只读复用模式未命中可复用媒体节点，未执行新建或重新提交", project.Revision), false, nil
	}
	expanded, missingSourceID := expandMediaSourcesWithAnchorCards(project.Nodes, sourceIDs, mode)
	if missingSourceID != "" {
		return nodeNotFound(missingSourceID), false, nil
	}
	sourceTypes := expanded.EffectiveSourceTypes
	imageRefs := expanded.ImageRefs
	videoRefs := expanded.VideoRefs
	audioRefs := expanded.AudioRefs
	taskPrompt := composePromptWithAnchorBlock(prompt, expanded.AnchorPromptBlock)
	if name == "edit_image" {
		if len(imageRefs) == 0 {
			return map[string]any{"ok": false, "code": "invalid_arguments", "message": "edit_image 至少需要一个真实图片节点作为来源"}, false, nil
		}
		hasValidImageSource := false
		for _, ref := range imageRefs {
			if strings.TrimSpace(ref.StorageKey) != "" || strings.TrimSpace(ref.URL) != "" {
				hasValidImageSource = true
				break
			}
		}
		if !hasValidImageSource {
			return map[string]any{"ok": false, "code": "invalid_arguments", "message": "edit_image 来源图片节点缺少有效的存储资源键或可访问图片地址"}, false, nil
		}
	}

	// 预检参数与模型；generate_* 内部强制检查。
	preflightInput := map[string]any{
		"mode": mode, "prompt": prompt, "sourceNodeIds": sourceIDs, "sourceTypes": sourceTypes,
	}
	if selection.LogicalModelID != "" {
		preflightInput["logicalModelId"] = selection.LogicalModelID
	}
	if selection.ChannelID != "" {
		preflightInput["channelId"] = selection.ChannelID
		preflightInput["modelKey"] = selection.ModelKey
	}
	for _, key := range []string{"size", "count", "seconds", "generateAudio", "promptExtend", "outputFormat", "cameraFixed", "returnLastFrame", "voice", "instructions"} {
		if value, exists := args[key]; exists {
			preflightInput[key] = value
		}
	}
	for _, key := range []string{"quality", "imageResolution", "vquality", "videoOperation"} {
		if value := stringArg(args, key); value != "" {
			preflightInput[key] = value
		}
	}
	if mode == "video" {
		if videoOp := stringArg(args, "videoOperation"); videoOp != "" {
			preflightInput["operation"] = videoOp
		}
	}
	if name == "edit_image" {
		preflightInput["action"] = "edit"
	}
	hasExplicitSize := stringArg(args, "size") != ""
	var normalized map[string]any
	var preflightSelection map[string]any
	if r.deps.catalog != nil {
		applyMediaDefaults(preflightInput, execCtx.Selection.Media[mode])
		preflight, pfErr := r.deps.catalog.PreflightMedia(execCtx.Ctx, execCtx.UserID, preflightInput)
		if pfErr == nil && !hasExplicitSize && stringValue(preflightInput["size"]) != "" {
			if okValue, _ := preflight["ok"].(bool); !okValue && isOnlySizeCapabilityMismatch(preflight) {
				delete(preflightInput, "size")
				preflight, pfErr = r.deps.catalog.PreflightMedia(execCtx.Ctx, execCtx.UserID, preflightInput)
			}
		}
		if pfErr != nil {
			return map[string]any{"ok": false, "code": "preflight_failed", "message": pfErr.Error()}, false, nil
		}
		if okValue, _ := preflight["ok"].(bool); !okValue {
			result := map[string]any{
				"ok": false, "errorClass": "invalid_arguments", "requiredAction": "fix_arguments", "retryable": false,
				"code": "preflight_failed",
			}
			for key, value := range preflight {
				if key != "ok" {
					result[key] = value
				}
			}
			if code, _ := preflight["code"].(string); code != "" {
				result["code"] = code
			}
			if message, _ := preflight["message"].(string); message != "" {
				result["message"] = message
			}
			return result, false, nil
		}
		normalized, _ = preflight["normalized"].(map[string]any)
		preflightSelection, _ = preflight["selection"].(map[string]any)
	}
	if selection.LogicalModelID == "" && selection.ChannelID == "" && selection.ModelKey == "" {
		if preflightSelection != nil {
			if kind, _ := preflightSelection["kind"].(string); kind == "logical" {
				selection.LogicalModelID = stringValue(preflightSelection["logicalModelId"])
			} else {
				selection.ChannelID = stringValue(preflightSelection["channelId"])
				selection.ModelKey = stringValue(preflightSelection["modelKey"])
			}
		} else if normalized != nil {
			selection.ChannelID = stringValue(normalized["channelId"])
			selection.ModelKey = stringValue(normalized["model"])
		}
	}

	title := stringArg(args, "title")
	if title == "" && reusableNode != nil {
		title = nodeTitleOf(reusableNode)
	}
	if title == "" {
		title = kernel.FirstNonBlankRaw(kernel.TruncateRunes(prompt, 32), map[string]string{"image": "图片", "video": "视频", "audio": "音频"}[mode])
	}
	// 规范视频秒数只取预检/规范化输入与有效偏好；分析时长不计入生成秒数。
	seconds := 0
	if mode == "video" {
		seconds = resolveVideoSeconds(args, normalized, execCtx.Selection.Media["video"])
	}
	if execCtx.MediaBudget != nil {
		if allowed, code := execCtx.MediaBudget.Allow(name, seconds); !allowed {
			message := fmt.Sprintf("本轮最多提交 %d 个生成任务，已停止继续提交", execCtx.MediaBudget.MaxTasks)
			if code == "video_seconds_budget_exceeded" {
				message = fmt.Sprintf("本轮视频生成累计秒数不能超过 %d 秒，请缩短时长或减少视频数量", execCtx.MediaBudget.MaxVideoSeconds)
			}
			return map[string]any{
				"ok": false, "code": code, "errorClass": "admission_failure", "retryable": false,
				"requiredAction": "report_to_user", "message": message,
			}, false, nil
		}
	}
	// 1) 创建或复用节点与来源连线。
	sizeSpec := agentservice.NodeSize(targetType)
	nodeID := newID(targetType)
	if reuseNodeID != "" {
		nodeID = reuseNodeID
	}
	createdNodeIDs := []string{nodeID}
	if reuseNodeID != "" {
		createdNodeIDs = []string{}
	}
	metadata := map[string]any{
		"content": "", "prompt": prompt, "status": "idle",
	}
	if normalized != nil {
		for _, key := range []string{"size", "quality", "imageResolution", "count", "videoSeconds", "vquality", "videoGenerateAudio", "videoPromptExtend", "videoOutputFormat", "videoCameraFixed", "videoReturnLastFrame", "audioVoice", "audioInstructions", "audioFormat", "audioSpeed", "model", "channelId", "logicalModelId"} {
			if value, exists := normalized[key]; exists && value != nil && value != "" {
				metadata[key] = value
			}
		}
		if mode == "video" {
			agentservice.ApplyVideoExtendedOptionsToMetadata(metadata, normalized)
		}
	}
	for _, key := range []string{"size", "quality", "imageResolution"} {
		// 优先保留预检归一化后的非空 size（例如比例已由预检映射为像素尺寸）；仅当预检未返回非空值时回退工具入参。
		if key == "size" && stringValue(metadata["size"]) != "" {
			continue
		}
		if value := stringArg(args, key); value != "" {
			metadata[key] = value
		}
	}
	if mode == "video" {
		if value := stringArg(args, "vquality"); value != "" && stringValue(metadata["vquality"]) == "" {
			metadata["vquality"] = value
		}
	}
	switch mode {
	case "image":
		if name == "edit_image" || len(imageRefs) > 0 {
			metadata["generationType"] = "edit"
		} else {
			metadata["generationType"] = "generation"
		}
		applyImageMediaMetadata(metadata, args)
	case "video":
		applyVideoMediaMetadata(metadata, args, seconds)
	case "audio":
		applyAudioMediaMetadata(metadata, args)
	}
	if selection.LogicalModelID != "" {
		metadata["logicalModelId"] = selection.LogicalModelID
	}
	if selection.ChannelID != "" {
		metadata["channelId"] = selection.ChannelID
		metadata["model"] = selection.ModelKey
	}
	// 节点同时保存规范生图/生视频合同与 composerContent，避免前端节点面板回退到标题而丢失完整提示词。
	metadata["composerContent"] = prompt
	metadata["generationSpec"] = mediaGenerationSpec(mode, prompt, metadata, selection, project.Nodes, sourceIDs)
	attemptID := fmt.Sprintf("agent-%x", sha256.Sum256([]byte(execCtx.RunID+"\x00"+execCtx.CallID)))
	metadata["status"] = "loading"
	metadata["clientTaskId"] = attemptID
	var createdNode map[string]any
	var connectionIDs []string
	createResult, _, err := r.applyCanvasWrite(execCtx, func(snapshot projectSnapshot) (writeOutcome, error) {
		for _, id := range sourceIDs {
			if findNode(snapshot.Nodes, id) == nil {
				return writeOutcome{}, fmt.Errorf("找不到节点 %s", id)
			}
		}
		if reuseNodeID != "" {
			node := findNode(snapshot.Nodes, nodeID)
			if node == nil {
				return writeOutcome{}, fmt.Errorf("找不到节点 %s", nodeID)
			}
			// 每次 CAS 冲突重读后重新检查占用与锁定状态，禁止覆盖已锁定节点或把并发任务当作自己的节点继续提交。
			current := metadataOf(node)
			if locked, _ := current["locked"].(bool); locked {
				return writeOutcome{result: map[string]any{
					"ok": false, "code": "node_locked", "submitted": false, "retryable": false, "requiredAction": "report_to_user",
					"nodeId": reuseNodeID, "message": "节点已锁定，请先解锁后再生成",
				}}, nil
			}
			if nodeTypeOf(node) != targetType || stringValue(current["status"]) == "loading" || stringValue(current["status"]) == "success" || stringValue(current["clientTaskId"]) != stringValue(metadataOf(reusableNode)["clientTaskId"]) || stringValue(current["taskId"]) != stringValue(metadataOf(reusableNode)["taskId"]) {
				return writeOutcome{result: stateConflictResult("媒体节点归属已变化，未重复提交", snapshot.Revision)}, nil
			}
			createdNode = cloneObject(node)
			if title != "" {
				createdNode["title"] = title
			}
			existingMeta := metadataOf(node)
			patch := map[string]any{}
			before := map[string]any{}
			setPatch := func(key string, value any) {
				path := "metadata." + key
				if existing, exists := existingMeta[key]; exists {
					before[path] = existing
				} else {
					before[path] = nil
				}
				patch[path] = value
			}
			clearKeys := reuseMediaNodeClearKeys(existingMeta)
			for _, key := range clearKeys {
				if _, exists := metadata[key]; exists {
					continue
				}
				path := "metadata." + key
				if existing, hasExisting := existingMeta[key]; hasExisting {
					before[path] = existing
				} else {
					before[path] = nil
				}
				patch[path] = nil
			}
			for key, value := range metadata {
				setPatch(key, value)
			}
			if title != "" && title != nodeTitleOf(node) {
				patch["title"] = title
				before["title"] = nodeTitleOf(node)
			}
			createdMetadata := metadataOf(createdNode)
			for _, key := range clearKeys {
				if _, exists := metadata[key]; exists {
					continue
				}
				delete(createdMetadata, key)
			}
			for key, value := range metadata {
				createdMetadata[key] = value
			}
			createdNode["metadata"] = createdMetadata
			ops := []map[string]any{{"type": "patch_node", "id": nodeID, "patch": patch, "before": before}}
			connectionIDs = make([]string, 0, len(sourceIDs))
			for _, sourceID := range sourceIDs {
				existingConnectionID := ""
				for _, connection := range snapshot.Connections {
					if stringValue(connection["fromNodeId"]) == sourceID && stringValue(connection["toNodeId"]) == nodeID && stringValue(connection["id"]) != "" {
						existingConnectionID = stringValue(connection["id"])
						break
					}
				}
				if existingConnectionID != "" {
					connectionIDs = append(connectionIDs, existingConnectionID)
					continue
				}
				connectionID := newID("conn")
				connectionIDs = append(connectionIDs, connectionID)
				ops = append(ops, map[string]any{
					"type":       "create_connection",
					"connection": map[string]any{"id": connectionID, "fromNodeId": sourceID, "toNodeId": nodeID},
				})
			}
			return writeOutcome{
				ops: ops,
				result: map[string]any{
					"ok": true, "nodeId": nodeID, "createdNodeIds": createdNodeIDs, "reused": true,
					"connectionIds": connectionIDs, "type": targetType, "status": stringValue(metadata["status"]),
				},
				nodeIDs: append([]string{nodeID}, connectionIDs...),
			}, nil
		}
		center := agentservice.NextNodeCenter(layoutNodes(snapshot.Nodes), sourceIDs, targetType, &sizeSpec, canvasCenterFromProjectRaw(snapshot))
		createdNode = map[string]any{
			"id": nodeID, "type": targetType, "title": title,
			"position": map[string]any{"x": center.X - sizeSpec.Width/2, "y": center.Y - sizeSpec.Height/2},
			"width":    sizeSpec.Width, "height": sizeSpec.Height,
			"metadata": metadata,
		}
		ops := []map[string]any{{"type": "create_node", "node": createdNode}}
		connectionIDs = make([]string, 0, len(sourceIDs))
		for _, sourceID := range sourceIDs {
			connectionID := newID("conn")
			connectionIDs = append(connectionIDs, connectionID)
			ops = append(ops, map[string]any{
				"type":       "create_connection",
				"connection": map[string]any{"id": connectionID, "fromNodeId": sourceID, "toNodeId": nodeID},
			})
		}
		return writeOutcome{
			ops: ops,
			result: map[string]any{
				"ok": true, "nodeId": nodeID, "createdNodeIds": createdNodeIDs,
				"connectionIds": connectionIDs, "type": targetType, "status": stringValue(metadata["status"]),
			},
			nodeIDs: append([]string{nodeID}, connectionIDs...),
		}, nil
	})
	if err != nil {
		return nil, false, err
	}
	if okValue, _ := createResult["ok"].(bool); !okValue {
		return createResult, false, nil
	}
	// 2) 提交生成任务并等待终态。
	options := map[string]any{}
	for _, key := range []string{"size", "quality", "imageResolution", "vquality", "count", "seconds", "generateAudio", "promptExtend", "outputFormat", "cameraFixed", "returnLastFrame", "voice", "instructions", "videoOperation"} {
		if value, exists := args[key]; exists {
			if str, isStr := value.(string); isStr && strings.TrimSpace(str) == "" {
				continue
			}
			options[key] = value
		}
	}
	if normalized != nil {
		if normSize := stringValue(normalized["size"]); normSize != "" {
			options["size"] = normSize
		}
		for key, value := range normalized {
			if str, isStr := value.(string); isStr && strings.TrimSpace(str) == "" {
				continue
			}
			if _, exists := options[key]; !exists && value != nil {
				options[key] = value
			}
		}
	}
	if mode == "video" && seconds > 0 {
		options["seconds"] = seconds
		options["videoSeconds"] = seconds
	}
	operation := mode
	if mode == "video" {
		if videoOp := kernel.FirstNonBlankRaw(stringArg(args, "videoOperation"), stringValue(options["videoOperation"])); videoOp != "" {
			operation = videoOp
		}
	}
	taskReq := agentdto.MediaTaskRequest{
		UserID: execCtx.UserID, RunID: execCtx.RunID, ProjectID: execCtx.ProjectID, NodeID: nodeID,
		TaskType: taskType, Operation: operation, Mode: mode, Prompt: taskPrompt, Selection: selection,
		Options: options, ReferenceImages: imageRefs, ReferenceVideos: videoRefs, ReferenceAudios: audioRefs,
		IdempotencyKey: "agent:" + execCtx.RunID + ":tool:" + execCtx.CallID + ":media",
		ClientTaskID:   attemptID, SourceID: execCtx.ProjectID,
		AgentTurnID: execCtx.AgentTurnID, MaxCredits: execCtx.MaxCredits,
		MaxGenerationTasks: execCtx.MaxGenerationTasks, MaxVideoSeconds: execCtx.MaxVideoSeconds,
		VideoSeconds: seconds,
	}
	if execCtx.PreparePayment != nil {
		if err := execCtx.PreparePayment(taskReq); err != nil {
			return nil, false, err
		}
		return map[string]any{"ok": false, "code": "waiting_approval"}, false, nil
	}
	return r.submitPrepared(execCtx, name, taskReq, createdNode, createdNodeIDs, connectionIDs, reuseNodeID, title, targetType, seconds)
}
