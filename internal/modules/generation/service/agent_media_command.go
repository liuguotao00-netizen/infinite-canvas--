package service

import (
	"errors"
	"fmt"
	"strings"

	channelsservice "mfncanvas/internal/modules/channels/service"
)

// AgentMediaRef 是 Agent 发起媒体生成任务时的单个参考素材定位。
type AgentMediaRef struct {
	StorageKey string
	URL        string
	MimeType   string
	Role       string
}

// AgentMediaModelSelection 是 Agent 预检确认后的媒体模型选择（逻辑模型或渠道模型二选一）。
type AgentMediaModelSelection struct {
	LogicalModelID string
	ChannelID      string
	ModelKey       string
}

// AgentMediaCommandInput 是 Agent 媒体生成规范任务请求的业务入参。
type AgentMediaCommandInput struct {
	RunID              string
	ProjectID          string
	NodeID             string
	Mode               string
	TaskType           string
	Operation          string
	Prompt             string
	Selection          AgentMediaModelSelection
	Options            map[string]any
	ReferenceImages    []AgentMediaRef
	ReferenceVideos    []AgentMediaRef
	ReferenceAudios    []AgentMediaRef
	ClientTaskID       string
	IdempotencyKey     string
	AgentTurnID        string
	MaxCredits         float64
	MaxGenerationTasks int
	MaxVideoSeconds    int
}

// BuildAgentMediaTaskRequest 将 Agent 媒体生成请求规范化为标准 CreateTaskRequest：
// 统一承担图片/视频/音频选项映射、视频 operation 推导与 logicalModelId / channelId 互斥校验。
func BuildAgentMediaTaskRequest(req AgentMediaCommandInput) (CreateTaskRequest, error) {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	taskType := strings.TrimSpace(req.TaskType)
	if taskType == "" {
		switch mode {
		case "image", "video", "audio":
			taskType = "canvas_" + mode
		default:
			return CreateTaskRequest{}, fmt.Errorf("不支持的媒体模式 %s", mode)
		}
	}
	selection := req.Selection
	if strings.TrimSpace(selection.LogicalModelID) == "" && (strings.TrimSpace(selection.ChannelID) == "" || strings.TrimSpace(selection.ModelKey) == "") {
		return CreateTaskRequest{}, errors.New("媒体任务缺少已预检的模型选择")
	}
	config, options, operation := map[string]any{}, req.Options, strings.TrimSpace(req.Operation)
	explicitVideoOp := ""
	switch mode {
	case "image":
		if operation == "" {
			operation = "image"
		}
		config["count"] = "1"
		if count, ok := agentCommandNumber(options["count"]); ok && count >= 1 {
			config["count"] = fmt.Sprintf("%d", int(count))
		}
		for _, key := range []string{"size", "quality", "imageResolution"} {
			if value := agentCommandString(options[key]); value != "" {
				config[key] = value
			}
		}
		if value, exists := options["transparentBackground"]; exists {
			config["transparentBackground"] = value
		}
		if params, ok := options["imageParameters"].(map[string]any); ok && len(params) > 0 {
			config["imageParameters"] = params
		}
	case "video":
		if validOp, ok := normalizeAgentVideoOperation(operation); ok {
			explicitVideoOp = validOp
		} else if validOp, ok := normalizeAgentVideoOperation(agentCommandString(options["videoOperation"])); ok {
			explicitVideoOp = validOp
		}
		if explicitVideoOp != "" {
			operation = explicitVideoOp
		} else {
			operation = inferAgentVideoOperation(len(req.ReferenceImages), len(req.ReferenceVideos), len(req.ReferenceAudios))
		}
		config["operation"] = operation
		if seconds, ok := agentCommandNumber(options["seconds"]); ok {
			config["videoSeconds"] = fmt.Sprintf("%d", int(seconds))
		} else if seconds, ok := agentCommandNumber(options["videoSeconds"]); ok {
			config["videoSeconds"] = fmt.Sprintf("%d", int(seconds))
		}
		for _, key := range []string{"size", "vquality"} {
			if value := agentCommandString(options[key]); value != "" {
				config[key] = value
			}
		}
		if value, ok := options["generateAudio"].(bool); ok {
			config["videoGenerateAudio"] = fmt.Sprintf("%t", value)
		} else if value := agentCommandString(options["videoGenerateAudio"]); value != "" {
			config["videoGenerateAudio"] = value
		}
		if value, ok := options["watermark"].(bool); ok {
			config["watermark"] = value
		} else if value := agentCommandString(options["watermark"]); value != "" {
			config["watermark"] = value
		}
		if value, ok := options["promptExtend"].(bool); ok {
			config["videoPromptExtend"] = value
		} else if value, ok := options["videoPromptExtend"].(bool); ok {
			config["videoPromptExtend"] = value
		} else if value := agentCommandString(options["videoPromptExtend"]); value != "" {
			config["videoPromptExtend"] = value
		}
		if value := strings.ToLower(agentCommandString(options["outputFormat"])); value == "mp4" || value == "mov" {
			config["videoOutputFormat"] = value
		} else if value := strings.ToLower(agentCommandString(options["videoOutputFormat"])); value == "mp4" || value == "mov" {
			config["videoOutputFormat"] = value
		}
		if value, ok := options["cameraFixed"].(bool); ok {
			config["videoCameraFixed"] = value
		} else if value, ok := options["videoCameraFixed"].(bool); ok {
			config["videoCameraFixed"] = value
		} else if value := agentCommandString(options["videoCameraFixed"]); value != "" {
			config["videoCameraFixed"] = value
		}
		if value, ok := options["returnLastFrame"].(bool); ok {
			config["videoReturnLastFrame"] = value
		} else if value, ok := options["videoReturnLastFrame"].(bool); ok {
			config["videoReturnLastFrame"] = value
		} else if value := agentCommandString(options["videoReturnLastFrame"]); value != "" {
			config["videoReturnLastFrame"] = value
		}
	case "audio":
		if operation == "" {
			operation = "audio"
		}
		audioMode := strings.ToLower(strings.TrimSpace(agentCommandString(options["audioMode"])))
		if audioMode == "" {
			audioMode = "tts"
		}
		if err := channelsservice.ValidateAudioModeAdmission(audioMode, len(req.ReferenceAudios)); err != nil {
			return CreateTaskRequest{}, err
		}
		config["audioMode"] = audioMode
		for _, pair := range [][2]string{
			{"voice", "audioVoice"}, {"audioVoice", "audioVoice"},
			{"instructions", "audioInstructions"}, {"audioInstructions", "audioInstructions"},
			{"audioFormat", "audioFormat"}, {"audioSpeed", "audioSpeed"},
			{"audioLanguage", "audioLanguage"}, {"audioDialect", "audioDialect"},
		} {
			if value := agentCommandString(options[pair[0]]); value != "" {
				config[pair[1]] = value
			}
		}
	}
	logicalModelID := strings.TrimSpace(selection.LogicalModelID)
	if logicalModelID != "" {
		if selection.ChannelID != "" || selection.ModelKey != "" {
			return CreateTaskRequest{}, errors.New("logicalModelId 与 channelId/modelKey 不能同时提供")
		}
	} else {
		config["channelId"], config["model"] = strings.TrimSpace(selection.ChannelID), strings.TrimSpace(selection.ModelKey)
	}
	metadata := map[string]any{"projectId": req.ProjectID, "nodeId": req.NodeID, "source": "agent", "agentRunId": req.RunID}
	if mode == "video" {
		if explicitVideoOp != "" {
			metadata["videoOperation"] = explicitVideoOp
			metadata["videoEditOperation"] = explicitVideoOp
		} else if operation == "reference_to_video" && len(req.ReferenceImages) > 0 && len(req.ReferenceAudios) > 0 {
			metadata["videoEditOperation"] = operation
		}
	}
	inputMap := map[string]any{
		"mode": mode, "operation": operation, "prompt": req.Prompt, "config": config,
		"referenceImages": agentMediaRefsToMaps(req.ReferenceImages),
		"referenceVideos": agentMediaRefsToMaps(req.ReferenceVideos),
		"referenceAudios": agentMediaRefsToMaps(req.ReferenceAudios),
		"metadata":        metadata,
	}
	return CreateTaskRequest{
		LogicalModelID: logicalModelID, Type: taskType, Operation: operation, Prompt: req.Prompt, Input: inputMap,
		Source: "agent", SourceID: req.ProjectID, NodeID: req.NodeID,
		ClientTaskID: req.ClientTaskID, IdempotencyKey: req.IdempotencyKey,
		Trusted: &TrustedTaskContext{
			Agent: true, AgentTurnID: strings.TrimSpace(req.AgentTurnID), MaxCredits: req.MaxCredits,
			MaxGenerationTasks: req.MaxGenerationTasks, MaxVideoSeconds: req.MaxVideoSeconds, MediaGeneration: true,
		},
	}, nil
}

func agentMediaRefsToMaps(refs []AgentMediaRef) []map[string]any {
	out := make([]map[string]any, 0, len(refs))
	for _, ref := range refs {
		item := map[string]any{}
		if strings.TrimSpace(ref.StorageKey) != "" {
			item["storageKey"] = ref.StorageKey
		}
		if strings.TrimSpace(ref.URL) != "" {
			item["url"] = ref.URL
		}
		if strings.TrimSpace(ref.MimeType) != "" {
			item["mimeType"] = ref.MimeType
		}
		if strings.TrimSpace(ref.Role) != "" {
			item["role"] = ref.Role
		}
		if len(item) > 0 {
			out = append(out, item)
		}
	}
	return out
}

func agentCommandString(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

// normalizeAgentVideoOperation 校验并标准化显式指定的视频操作类型；
// 占位值（如 "video"、"std"、"normal"、"draft"）或非法字符串返回 false，交由自动推导处理。
func normalizeAgentVideoOperation(raw string) (string, bool) {
	op := strings.ToLower(strings.TrimSpace(raw))
	switch op {
	case "text_to_video", "image_to_video", "audio_to_video", "reference_to_video", "extend", "enhance", "depth":
		return op, true
	default:
		return "", false
	}
}

// inferAgentVideoOperation 按参考素材组合推导视频生成操作：
// 存在参考视频、参考图超过 2 张、或参考图与参考音频同时存在时统一归入全能参考 reference_to_video；
// 仅 1-2 张参考图归入 image_to_video；仅参考音频归入 audio_to_video；无参考素材归入 text_to_video。
func inferAgentVideoOperation(imageCount, videoCount, audioCount int) string {
	switch {
	case videoCount > 0 || imageCount > 2 || (imageCount > 0 && audioCount > 0):
		return "reference_to_video"
	case imageCount > 0:
		return "image_to_video"
	case audioCount > 0:
		return "audio_to_video"
	default:
		return "text_to_video"
	}
}

func agentCommandNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	default:
		return 0, false
	}
}
