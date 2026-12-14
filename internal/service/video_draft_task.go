package service

import (
	"encoding/json"
	"fmt"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func prepareVideoDraftTask(actor model.AuthUser, req *CreateTaskRequest, input map[string]any) error {
	metadata, _ := input["metadata"].(map[string]any)
	if metadata == nil {
		metadata = map[string]any{}
		input["metadata"] = metadata
	}
	delete(metadata, "videoDraftProviderTaskId")
	delete(metadata, "videoDraftRouteId")
	sourceID := strings.TrimSpace(fmt.Sprint(metadata["videoDraftSourceTaskId"]))
	if sourceID == "<nil>" {
		sourceID = ""
	}
	creating, _ := metadata["videoDraft"].(bool)
	if !creating && sourceID == "" {
		return nil
	}
	projectID := strings.TrimSpace(req.SourceID)
	taskType := strings.TrimSpace(req.Type)
	mode := strings.TrimSpace(fmt.Sprint(input["mode"]))
	if (taskType != "canvas_video" && taskType != "video") || mode != "video" || projectID == "" || (creating && sourceID != "") || taskInputUsesWorkflowProvider(input) {
		return BadAuthRequest("视频样片请求无效")
	}
	if creating {
		return nil
	}
	source, found, err := repository.GetTaskForUser(actor.ID, sourceID)
	if err != nil {
		return err
	}
	if !found || (source.Type != "canvas_video" && source.Type != "video") || source.Status != model.TaskStatusSucceeded || source.ProjectID != projectID || strings.TrimSpace(source.ProviderRequestID) == "" {
		return BadAuthRequest("找不到当前画布中已完成的样片任务")
	}
	var originalFields map[string]any
	if json.Unmarshal([]byte(source.InputJSON), &originalFields) != nil || strings.TrimSpace(fmt.Sprint(originalFields["mode"])) != "video" {
		return BadAuthRequest("原样片任务数据无效")
	}
	originalMetadata, _ := originalFields["metadata"].(map[string]any)
	if draft, _ := originalMetadata["videoDraft"].(bool); !draft {
		return BadAuthRequest("原任务没有使用当前协议创建样片，请重新生成样片")
	}
	if source.LogicalModelID != "" && req.LogicalModelID != "" && source.LogicalModelID != req.LogicalModelID {
		return BadAuthRequest("生成成片必须使用原样片的模型")
	}
	config, _ := input["config"].(map[string]any)
	originalConfig, _ := originalFields["config"].(map[string]any)
	if config == nil || originalConfig == nil {
		return InvalidModelSelection("缺少模型配置")
	}
	for _, key := range []string{"size", "videoSeconds", "videoGenerateAudio", "videoWatermark", "channelId", "model"} {
		delete(config, key)
		if value, ok := originalConfig[key]; ok {
			config[key] = value
		}
	}
	delete(input, "capabilityOptions")
	for _, key := range []string{"referenceImages", "referenceVideos", "referenceAudios"} {
		delete(input, key)
		if items, exists := originalFields[key]; exists {
			input[key] = items
		}
	}
	if source.Operation != "" {
		req.Operation = source.Operation
	}
	metadata["videoEditOperation"] = source.Operation
	metadata["videoDraftProviderTaskId"] = source.ProviderRequestID
	metadata["videoDraftRouteId"] = source.RouteID
	return nil
}
