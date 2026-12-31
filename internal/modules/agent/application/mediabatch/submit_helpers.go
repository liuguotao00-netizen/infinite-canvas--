package mediabatch

import (
	"context"
	"errors"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

// BuildItemToolArgs 构造供单条媒体预览与执行器消费的规范工具参数，并校验规格哈希与批量模式。
func BuildItemToolArgs(mode string, item *BatchItem) (string, map[string]any, error) {
	if item == nil {
		return "", nil, errors.New("批量条目为空")
	}
	cleanOpts := CleanMediaOptions(item.Options)
	if item.SpecHash != "" {
		currentSpec := ComputeSpecHash(item.NodeID, mode, item.Prompt, item.DurationSeconds, cleanOpts, item.SourceNodeIDs)
		if currentSpec != item.SpecHash {
			return "", nil, errors.New("批量条目规格已变化，未提交")
		}
	}
	sourceIDs := item.SourceNodeIDs
	if sourceIDs == nil {
		sourceIDs = []string{}
	}
	args := map[string]any{
		"nodeId":        item.NodeID,
		"prompt":        item.Prompt,
		"sourceNodeIds": sourceIDs,
	}
	for k, v := range cleanOpts {
		args[k] = v
	}
	if mode == "video" && item.DurationSeconds > 0 {
		args["seconds"] = item.DurationSeconds
	}
	if logicalID := strings.TrimSpace(item.Selection.LogicalModelID); logicalID != "" {
		args["logicalModelId"] = logicalID
	} else if ch, mk := strings.TrimSpace(item.Selection.ChannelID), strings.TrimSpace(item.Selection.ModelKey); ch != "" && mk != "" {
		args["channelId"] = ch
		args["modelKey"] = mk
	}
	toolName := map[string]string{
		"image": "generate_image",
		"video": "generate_video",
		"audio": "generate_audio",
	}[mode]
	if toolName == "" {
		return "", nil, errors.New("无效的批量模式")
	}
	return toolName, args, nil
}

// AlignPreviewOperations 将占位画布 patch 操作中的 clientTaskId 与批次稳定幂等键对齐，
// 并为批量自动新建节点标记 textInputMode=prompt-only。
func AlignPreviewOperations(operations []map[string]any, clientTaskID string, createNode bool) {
	for _, op := range operations {
		if op["type"] != "patch_node" {
			continue
		}
		if patch, ok := op["patch"].(map[string]any); ok {
			if _, hasKey := patch["metadata.clientTaskId"]; hasKey {
				patch["metadata.clientTaskId"] = clientTaskID
			}
			if createNode {
				if spec, isMap := patch["metadata.generationSpec"].(map[string]any); isMap && spec != nil {
					spec["textInputMode"] = "prompt-only"
				}
			}
		}
	}
}

// ApplyVideoPreferenceDefaults 为视频批量未显式传入的 4 项扩展参数继承画布全局视频偏好配置。
func ApplyVideoPreferenceDefaults(mode string, cleanOpts map[string]any, mediaPrefs map[string]agentdto.MediaPreference) {
	if cleanOpts == nil || !strings.EqualFold(strings.TrimSpace(mode), "video") {
		return
	}
	vPref, ok := mediaPrefs["video"]
	if !ok {
		return
	}
	if _, exists := cleanOpts["promptExtend"]; !exists && vPref.PromptExtend != nil {
		cleanOpts["promptExtend"] = *vPref.PromptExtend
	}
	if _, exists := cleanOpts["outputFormat"]; !exists && strings.TrimSpace(vPref.OutputFormat) != "" {
		cleanOpts["outputFormat"] = strings.TrimSpace(vPref.OutputFormat)
	}
	if _, exists := cleanOpts["cameraFixed"]; !exists && vPref.CameraFixed != nil {
		cleanOpts["cameraFixed"] = *vPref.CameraFixed
	}
	if _, exists := cleanOpts["returnLastFrame"]; !exists && vPref.ReturnLastFrame != nil {
		cleanOpts["returnLastFrame"] = *vPref.ReturnLastFrame
	}
}

// ResolveBatchModelSelection 为 generate_media_batch 解析权威模型选择：
// 工具显式参数优先 -> 回退 Run 画布默认媒体模型 -> 仍缺失时由目录预检解析当前账号默认可用模型。
func ResolveBatchModelSelection(
	ctx context.Context,
	catalog agentdto.CatalogPort,
	userID, mode string,
	mediaPrefs map[string]agentdto.MediaPreference,
	explicit agentdto.ModelSelection,
	cleanOpts map[string]any,
) agentdto.ModelSelection {
	hasSelection := func(sel agentdto.ModelSelection) bool {
		return sel.LogicalModelID != "" || (sel.ChannelID != "" && sel.ModelKey != "")
	}
	if hasSelection(explicit) {
		return explicit
	}
	if pref, ok := mediaPrefs[mode]; ok {
		fallback := agentdto.ModelSelection{
			LogicalModelID: strings.TrimSpace(pref.LogicalModelID),
			ChannelID:      strings.TrimSpace(pref.ChannelID),
			ModelKey:       strings.TrimSpace(pref.ModelKey),
		}
		if hasSelection(fallback) {
			return fallback
		}
	}
	if catalog == nil {
		return explicit
	}
	input := map[string]any{"mode": mode}
	if size, _ := cleanOpts["size"].(string); strings.TrimSpace(size) != "" {
		input["size"] = strings.TrimSpace(size)
	}
	pf, err := catalog.PreflightMedia(ctx, userID, input)
	if err != nil || pf == nil {
		return explicit
	}
	if rawSel, ok := pf["selection"].(map[string]any); ok {
		str := func(v any) string { s, _ := v.(string); return strings.TrimSpace(s) }
		resolved := agentdto.ModelSelection{
			LogicalModelID: str(rawSel["logicalModelId"]),
			ChannelID:      str(rawSel["channelId"]),
			ModelKey:       str(rawSel["modelKey"]),
		}
		if hasSelection(resolved) {
			return resolved
		}
	}
	return explicit
}
