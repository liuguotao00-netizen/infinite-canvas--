package tools

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/deliveryreceipt"
	"mfncanvas/internal/shared/effectiveinput"
)

func taskSuccessStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "succeeded", "success", "completed":
		return true
	default:
		return false
	}
}

func mediaDeliveryReceipt(nodeID, taskID string, mediaFields map[string]any) *deliveryreceipt.Receipt {
	if nodeID == "" || taskID == "" || len(mediaFields) == 0 {
		return nil
	}
	resourceKey := kernel.FirstNonBlankRaw(stringValue(mediaFields["storageKey"]), nonDataContent(stringValue(mediaFields["content"])), stringValue(mediaFields["assetId"]))
	receipt := deliveryreceipt.New(deliveryreceipt.Input{
		SourceKind: "task", TaskID: taskID, OutputIndex: 0, TargetNode: nodeID, Intent: "replace", ResourceKey: resourceKey,
	})
	return &receipt
}

func deliveryReceiptValue(receipt *deliveryreceipt.Receipt) map[string]any {
	if receipt == nil {
		return nil
	}
	out := map[string]any{
		"receiptKey": receipt.ReceiptKey, "sourceKind": receipt.SourceKind,
		"outputIndex": receipt.OutputIndex, "targetNodeId": receipt.TargetNode,
		"intent": receipt.Intent, "createdAt": receipt.CreatedAt,
	}
	if receipt.TaskID != "" {
		out["taskId"] = receipt.TaskID
	}
	if receipt.StepID != "" {
		out["stepId"] = receipt.StepID
	}
	if receipt.ResourceKey != "" {
		out["resourceKey"] = receipt.ResourceKey
	}
	if receipt.VersionID != "" {
		out["versionId"] = receipt.VersionID
	}
	return out
}

// attachDeliveredMediaResult 把已交付任务的真实媒体字段与交付回执附加到回执结果，便于解锁/换回目标后恢复且不重复扣费。
func attachDeliveredMediaResult(result map[string]any, nodeID, taskID, status string, raw map[string]any, text string) {
	if result == nil || !taskSuccessStatus(status) {
		return
	}
	mediaFields := extractMediaFields(raw, text)
	if len(mediaFields) == 0 {
		return
	}
	for key, value := range mediaFields {
		if _, exists := result[key]; !exists {
			result[key] = value
		}
	}
	if receipt := mediaDeliveryReceipt(nodeID, taskID, mediaFields); receipt != nil {
		if _, exists := result["deliveryReceipt"]; !exists {
			result["deliveryReceipt"] = deliveryReceiptValue(receipt)
		}
	}
}

// applyMediaDefaults 将当前 Run 的项目偏好补全到缺失参数；覆盖模型时必须整组覆盖，不能混入文本选模。
func applyMediaDefaults(input map[string]any, p agentdto.MediaPreference) {
	if stringValue(input["logicalModelId"]) == "" && stringValue(input["modelKey"]) == "" && stringValue(input["channelId"]) == "" {
		if p.LogicalModelID != "" {
			input["logicalModelId"] = p.LogicalModelID
		} else if p.ChannelID != "" {
			input["channelId"] = p.ChannelID
			input["modelKey"] = p.ModelKey
		}
	}
	for k, v := range map[string]string{"size": p.Size, "quality": p.Quality, "vquality": p.Vquality, "voice": p.Voice, "instructions": p.Instructions, "audioFormat": p.AudioFormat, "audioSpeed": p.AudioSpeed} {
		if _, ok := input[k]; !ok && v != "" {
			input[k] = v
		}
	}
	if _, ok := input["seconds"]; !ok && p.Seconds != 0 {
		input["seconds"] = p.Seconds
	}
	if _, ok := input["generateAudio"]; !ok && p.GenerateAudio != nil {
		input["generateAudio"] = *p.GenerateAudio
	}
}

func metadataIntValue(metadata map[string]any, key string) (int, bool) {
	if value, ok := intArg(metadata, key); ok {
		return value, true
	}
	raw := strings.TrimSpace(stringValue(metadata[key]))
	if raw == "" {
		return 0, false
	}
	parsed, err := strconv.Atoi(raw)
	return parsed, err == nil
}

func metadataBoolValue(metadata map[string]any, key string) (bool, bool) {
	if value, ok := boolArg(metadata, key); ok {
		return value, true
	}
	switch strings.ToLower(strings.TrimSpace(stringValue(metadata[key]))) {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return false, false
	}
}

// mediaGenerationSpec 构造与前端 generation-contract 一致的节点生成合同，完整保留用户提示词与当前参数。
func mediaGenerationSpec(mode, prompt string, metadata map[string]any, selection agentdto.ModelSelection, sourceIDs, sourceTypes []string) map[string]any {
	var options map[string]any
	switch mode {
	case "image":
		options = imageSpecOptions(metadata)
	case "video":
		options = videoSpecOptions(metadata)
	case "audio":
		options = audioSpecOptions(metadata)
	default:
		options = map[string]any{}
	}
	var modelSelection map[string]any
	if selection.LogicalModelID != "" {
		modelSelection = map[string]any{"kind": "logical", "logicalModelId": selection.LogicalModelID}
	} else if selection.ChannelID != "" && selection.ModelKey != "" {
		modelSelection = map[string]any{"kind": "channel", "channelId": selection.ChannelID, "modelKey": selection.ModelKey}
	} else if logical := stringValue(metadata["logicalModelId"]); logical != "" {
		modelSelection = map[string]any{"kind": "logical", "logicalModelId": logical}
	} else if channel := stringValue(metadata["channelId"]); channel != "" {
		if model := stringValue(metadata["model"]); model != "" {
			modelSelection = map[string]any{"kind": "channel", "channelId": channel, "modelKey": model}
		}
	}
	bindings := make([]any, 0, len(sourceIDs))
	for index, nodeID := range sourceIDs {
		nodeType := ""
		if index < len(sourceTypes) {
			nodeType = sourceTypes[index]
		}
		mediaType := "image"
		switch nodeType {
		case "video":
			mediaType = "video"
		case "audio":
			mediaType = "audio"
		case "text":
			mediaType = "text"
		}
		role := "reference"
		if mediaType == "text" {
			role = "source-text"
		}
		bindings = append(bindings, map[string]any{
			"id": nodeID, "nodeId": nodeID, "mediaType": mediaType, "role": role,
			"order": index, "resolution": "latest",
		})
	}
	textInputMode := "append-sources"
	if mode == "video" {
		textInputMode = "prompt-only"
	}
	spec := map[string]any{
		"version": 1, "mode": mode, "prompt": prompt, "options": options,
		"referenceBindings": bindings, "textInputMode": textInputMode,
	}
	if modelSelection != nil {
		spec["modelSelection"] = modelSelection
	}
	return spec
}

func mediaRefFromNode(node map[string]any) agentdto.MediaRefInfo {
	metadata := metadataOf(node)
	content := stringValue(metadata["content"])
	storageKey := stringValue(metadata["storageKey"])
	url := content
	if strings.HasPrefix(content, "data:") {
		url = ""
	}
	return agentdto.MediaRefInfo{
		StorageKey: storageKey, URL: url, MimeType: stringValue(metadata["mimeType"]),
	}
}

func nonDataContent(value string) string {
	lower := strings.ToLower(strings.TrimSpace(value))
	if strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "blob:") {
		return ""
	}
	return value
}

func (r *Registry) ensureGeneratedMediaAssetIfNeeded(execCtx *ExecContext, nodeID, taskID string, fields map[string]any) error {
	if r.deps.assets == nil || stringValue(fields["status"]) != "success" {
		return nil
	}
	if stringValue(fields["assetId"]) != "" {
		return nil
	}
	storageKey := strings.TrimSpace(stringValue(fields["storageKey"]))
	if !strings.HasPrefix(storageKey, "resource:") {
		return nil
	}
	kind := ""
	title := ""
	if r.deps.canvas != nil {
		if snap, err := r.deps.canvas.GetProject(execCtx.Ctx, execCtx.UserID, execCtx.ProjectID); err == nil {
			if node := findNode(snap.Nodes, nodeID); node != nil {
				switch strings.ToLower(strings.TrimSpace(nodeTypeOf(node))) {
				case "image", "panorama":
					kind = "image"
				case "video":
					kind = "video"
				case "audio":
					kind = "audio"
				}
				title = strings.TrimSpace(stringValue(node["title"]))
			}
		}
	}
	mimeType := strings.TrimSpace(stringValue(fields["mimeType"]))
	if kind == "" {
		switch {
		case strings.HasPrefix(strings.ToLower(mimeType), "video/"):
			kind = "video"
		case strings.HasPrefix(strings.ToLower(mimeType), "audio/"):
			kind = "audio"
		default:
			kind = "image"
		}
	}
	assetID, err := r.deps.assets.EnsureGeneratedMediaAsset(execCtx.Ctx, agentdto.MediaAssetRequest{
		UserID:     execCtx.UserID,
		Kind:       kind,
		Title:      title,
		StorageKey: storageKey,
		ContentURL: nonDataContent(stringValue(fields["content"])),
		MimeType:   mimeType,
		Bytes:      int64FromAny(fields["bytes"]),
		Width:      int(int64FromAny(fields["naturalWidth"])),
		Height:     int(int64FromAny(fields["naturalHeight"])),
		DurationMs: int64FromAny(fields["durationMs"]),
		TaskID:     taskID,
	})
	if err != nil {
		return err
	}
	if strings.TrimSpace(assetID) != "" {
		fields["assetId"] = strings.TrimSpace(assetID)
	}
	return nil
}

func int64FromAny(value any) int64 {
	switch typed := value.(type) {
	case int:
		return int64(typed)
	case int64:
		return typed
	case float64:
		return int64(typed)
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err == nil {
			return parsed
		}
	}
	return 0
}

func (r *Registry) writeMediaNodeState(execCtx *ExecContext, nodeID, attemptID, taskID string, fields map[string]any) error {
	// 终态媒体写回画布前，先在画布写事务外幂等登记至用户素材库以获取权威 assetId，
	// 严格遵守配额锁外置锁序，并彻底避免 canvas_asset_guard 报 canvas_media_assets_pending。
	if err := r.ensureGeneratedMediaAssetIfNeeded(execCtx, nodeID, taskID, fields); err != nil {
		return fmt.Errorf("画布写回失败: 媒体入库失败: %w", err)
	}
	result, _, err := r.applyCanvasWrite(execCtx, func(snapshot projectSnapshot) (writeOutcome, error) {
		node := findNode(snapshot.Nodes, nodeID)
		if node == nil {
			return writeOutcome{result: nodeNotFound(nodeID)}, nil
		}
		metadata := metadataOf(node)
		var receipt *deliveryreceipt.Receipt
		if stringValue(fields["status"]) == "success" && taskID != "" {
			resourceKey := kernel.FirstNonBlankRaw(stringValue(fields["storageKey"]), nonDataContent(stringValue(fields["content"])), stringValue(fields["assetId"]))
			created := deliveryreceipt.New(deliveryreceipt.Input{
				SourceKind: "task", TaskID: taskID, OutputIndex: 0, TargetNode: nodeID, Intent: "replace", ResourceKey: resourceKey,
			})
			receipt = &created
			// 写前核对目标：已有同键回执且已有输入快照时直接幂等返回；若缺回执或输入快照则一并补齐。
			if deliveryreceipt.ReceiptKeyFromMetadata(metadata) == created.ReceiptKey {
				if _, hasSnap := metadata["inputSnapshot"]; hasSnap {
					return writeOutcome{result: map[string]any{"ok": true}}, nil
				}
				if inputSnap := effectiveinput.BuildNodeInputSnapshot(snapshot.Nodes, snapshot.Connections, node); inputSnap != nil {
					patch := map[string]any{"metadata.inputSnapshot": inputSnap.Map()}
					before := map[string]any{"metadata.inputSnapshot": metadata["inputSnapshot"]}
					return writeOutcome{ops: []map[string]any{{"type": "patch_node", "id": nodeID, "patch": patch, "before": before}}, result: map[string]any{"ok": true}, nodeIDs: []string{nodeID}}, nil
				}
				return writeOutcome{result: map[string]any{"ok": true}}, nil
			}
			if deliveryreceipt.ReceiptKeyFromMetadata(metadata) == "" && stringValue(metadata["taskId"]) == taskID && stringValue(metadata["status"]) == "success" && deliveryreceipt.AlreadyDelivered(metadata, created) {
				patch := map[string]any{"metadata.deliveryReceipt": created}
				before := map[string]any{"metadata.deliveryReceipt": metadata["deliveryReceipt"]}
				if _, hasSnap := metadata["inputSnapshot"]; !hasSnap {
					if inputSnap := effectiveinput.BuildNodeInputSnapshot(snapshot.Nodes, snapshot.Connections, node); inputSnap != nil {
						patch["metadata.inputSnapshot"] = inputSnap.Map()
						before["metadata.inputSnapshot"] = metadata["inputSnapshot"]
					}
				}
				return writeOutcome{ops: []map[string]any{{"type": "patch_node", "id": nodeID, "patch": patch, "before": before}}, result: map[string]any{"ok": true}, nodeIDs: []string{nodeID}}, nil
			}
		}
		// 锁定节点不允许任何任务状态回写；保留真实回执与可恢复结果，待解锁后再补写，禁止覆盖或重新建单。
		if locked, ok := metadata["locked"].(bool); ok && locked {
			return writeOutcome{result: map[string]any{"ok": false, "code": "node_locked", "message": "节点已锁定，结果已保留待解锁后补写"}}, nil
		}
		bound := stringValue(metadata["taskId"])
		if stringValue(metadata["clientTaskId"]) != attemptID || stringValue(metadata["status"]) != "loading" || (bound != "" && bound != taskID) {
			return writeOutcome{result: stateConflictResult("媒体任务归属已变化", snapshot.Revision)}, nil
		}
		patch := map[string]any{}
		before := map[string]any{}
		if receipt != nil {
			fields["deliveryReceipt"] = *receipt
		}
		// 成功落盘时同事务写入与前端 node-dependencies.ts 完全同源的消费输入快照，
		// 避免 Agent 写回后的媒体节点触发「输入影响：缺少结果的输入快照」。
		if stringValue(fields["status"]) == "success" && fields["inputSnapshot"] == nil {
			mergedNode := mergeNodeWithFields(node, fields)
			if inputSnap := effectiveinput.BuildNodeInputSnapshot(snapshot.Nodes, snapshot.Connections, mergedNode); inputSnap != nil {
				fields["inputSnapshot"] = inputSnap.Map()
			}
		}
		for key, value := range fields {
			if value == nil {
				continue
			}
			path := "metadata." + key
			if existing, exists := metadata[key]; exists {
				before[path] = existing
			} else {
				before[path] = nil
			}
			patch[path] = value
		}
		// fields 中显式 nil 的 errorDetails 表示清空错误信息。
		if value, exists := fields["errorDetails"]; exists && value == nil {
			if _, had := metadata["errorDetails"]; had {
				patch["metadata.errorDetails"] = nil
				before["metadata.errorDetails"] = metadata["errorDetails"]
			}
		}
		if len(patch) == 0 {
			return writeOutcome{result: map[string]any{"ok": true}}, nil
		}
		return writeOutcome{
			ops:     []map[string]any{{"type": "patch_node", "id": nodeID, "patch": patch, "before": before}},
			result:  map[string]any{"ok": true},
			nodeIDs: []string{nodeID},
		}, nil
	})
	if err == nil && result["ok"] != true {
		return fmt.Errorf("画布写回失败: %v (%v)", result["message"], result["code"])
	}
	return err
}

func mergeNodeWithFields(node map[string]any, fields map[string]any) map[string]any {
	out := cloneObject(node)
	metadata := mapField(out, "metadata")
	if metadata == nil {
		metadata = map[string]any{}
	}
	for key, value := range fields {
		if value == nil {
			delete(metadata, key)
			continue
		}
		metadata[key] = value
	}
	out["metadata"] = metadata
	return out
}

func mediaMaterializationFact(result map[string]any, text string) map[string]any {
	if result == nil {
		if strings.TrimSpace(text) == "" {
			return nil
		}
		return map[string]any{"expected": 1, "materialized": 1}
	}
	var items []map[string]any
	if raw, ok := result["media"].([]any); ok {
		for _, item := range raw {
			if object, ok := item.(map[string]any); ok {
				items = append(items, object)
			}
		}
	}
	if len(items) == 0 {
		if raw, ok := result["outputs"].([]any); ok {
			for _, item := range raw {
				if object, ok := item.(map[string]any); ok {
					items = append(items, object)
				}
			}
		}
	}
	if len(items) == 0 {
		hasFields := len(extractMediaFields(result, text)) > 0
		if !hasFields {
			return nil
		}
		return map[string]any{"expected": 1, "materialized": 1}
	}
	failed := make([]int, 0)
	materialized := 0
	for index, item := range items {
		if mediaOutputMaterialized(item) {
			materialized++
		} else {
			failed = append(failed, index)
		}
	}
	fact := map[string]any{"expected": len(items), "materialized": materialized}
	if len(failed) > 0 {
		fact["failedOutputIndexes"] = failed
	}
	return fact
}

func mediaOutputMaterialized(item map[string]any) bool {
	for _, key := range []string{"dataUrl", "content", "url", "storageKey", "assetId", "materializedAssetId"} {
		if text := strings.TrimSpace(stringValue(item[key])); text != "" {
			return true
		}
	}
	return false
}

func extractMediaFields(result map[string]any, text string) map[string]any {
	fields := map[string]any{}
	if result != nil {
		if raw, ok := result["media"].([]any); ok && len(raw) > 0 {
			if first, ok := raw[0].(map[string]any); ok {
				copyMediaItem(fields, first)
			}
		}
		if len(fields) == 0 {
			if media, ok := result["media"].(map[string]any); ok {
				copyMediaItem(fields, media)
			}
		}
		if len(fields) == 0 {
			copyMediaItem(fields, result)
		}
		if storageKey, _ := result["storageKey"].(string); storageKey != "" {
			fields["storageKey"] = storageKey
		}
		if assetID := kernel.FirstNonBlankRaw(stringValue(result["assetId"]), stringValue(result["materializedAssetId"])); assetID != "" {
			fields["assetId"] = assetID
		}
	}
	if len(fields) == 0 && strings.TrimSpace(text) != "" {
		if safeContent := nonDataContent(strings.TrimSpace(text)); safeContent != "" {
			fields["content"] = safeContent
		}
	}
	if _, hasContent := fields["content"]; !hasContent {
		if url, _ := fields["url"].(string); url != "" {
			if safeContent := nonDataContent(url); safeContent != "" {
				fields["content"] = safeContent
			}
		}
	}
	delete(fields, "url")
	return fields
}

func copyMediaItem(out, item map[string]any) {
	// 严禁将 data: base64 内联数据写回画布节点，防止画布 JSON 膨胀。
	content := nonDataContent(kernel.FirstNonBlankRaw(stringValue(item["content"]), stringValue(item["url"]), stringValue(item["dataUrl"])))
	if content != "" {
		out["content"] = content
	}
	for _, key := range []string{"storageKey", "mimeType", "assetId", "durationMs", "bytes"} {
		if value, exists := item[key]; exists && value != nil && value != "" {
			out[key] = value
		}
	}
	if width, ok := directFloat(item["width"]); ok && width > 0 {
		out["naturalWidth"] = int(width)
	}
	if height, ok := directFloat(item["height"]); ok && height > 0 {
		out["naturalHeight"] = int(height)
	}
}

func nowRFC3339() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z07:00")
}
