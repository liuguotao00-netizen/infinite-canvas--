package application

import (
	"strconv"
	"strings"

	channelsvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
)

func protocolRequestFromInput(input channelsvc.Input) protocol.GenerationRequest {
	resolution := strings.TrimSpace(input.Config.VQuality)
	if input.Mode == "image" {
		resolution = strings.TrimSpace(input.Config.ImageResolution)
	}
	if input.Mode == "video" {
		if input.VideoCapability != nil && !channelsvc.VideoDurationSupported(input.VideoCapability) && input.VideoCapability.Processing == nil {
			input.Config.VideoSeconds = ""
		}
		if declared := generationsvc.VideoResolutionNameRequest(input.VideoCapability, resolution); declared != "" {
			resolution = declared
		}
	}
	aspectRatio := input.Config.Size
	if input.Mode == "image" && strings.TrimSpace(input.Config.InterfaceType) == "openai-image" {
		aspectRatio = generationsvc.NormalizePixelSize(aspectRatio)
	}
	images := protocolImageReferences(input)
	if input.Mode == "video" && strings.TrimSpace(input.Config.InterfaceType) == "volcengine-ark-seedance-25" {
		for _, image := range images {
			if image.Role == "first_frame" || image.Role == "last_frame" {
				aspectRatio = "adaptive"
				break
			}
		}
	}
	request := protocol.GenerationRequest{
		ImageParameters: generationsvc.ProtocolImageParameterValues(input.ImageParameters),
		Capability:      protocol.Capability(input.Mode),
		Model:           input.Config.Model,
		Prompt:          input.Prompt,
		Instructions:    kernel.FirstNonBlankRaw(strings.TrimSpace(input.SystemPrompt), strings.TrimSpace(input.Config.SystemPrompt)),
		Images:          images,
		Videos:          protocolMediaReferences(input.ReferenceVideos, "video"),
		Audios:          protocolMediaReferences(input.ReferenceAudios, "audio"),
		AspectRatio:     aspectRatio,
		Resolution:      resolution,
		Quality:         input.Config.Quality,
		GenerateAudio:   generationsvc.ParseBool(input.Config.VideoGenerateAudio, false),
		Watermark:       generationsvc.ParseBool(input.Config.VideoWatermark, false),
		Operation:       ProtocolVideoOperation(input),
		InterfaceType:   strings.TrimSpace(input.Config.InterfaceType),
		BaseURL:         strings.TrimSpace(input.Config.BaseURL),
		Extra: map[string]any{
			"videoSeconds":      input.Config.VideoSeconds,
			"audioMode":         input.Config.AudioMode,
			"audioVoice":        input.Config.AudioVoice,
			"audioFormat":       input.Config.AudioFormat,
			"audioSpeed":        input.Config.AudioSpeed,
			"audioInstructions": input.Config.AudioInstructions,
			"audioLanguage":     input.Config.AudioLanguage,
			"audioDialect":      input.Config.AudioDialect,
			"count":             input.Config.Count,
		},
	}
	for _, message := range input.Messages {
		role := strings.ToLower(strings.TrimSpace(message.Role))
		if role != "user" && role != "assistant" && role != "system" {
			continue
		}
		content, ok := protocolTextMessageContent(message.Content)
		if !ok {
			continue
		}
		request.Messages = append(request.Messages, protocol.Message{Role: role, Content: content})
	}
	request.Inputs = append(request.Inputs, request.Images...)
	request.Inputs = append(request.Inputs, request.Videos...)
	request.Inputs = append(request.Inputs, request.Audios...)
	if input.MaxOutputTokens > 0 {
		request.Extra["max_output_tokens"] = input.MaxOutputTokens
		request.Extra["max_tokens"] = input.MaxOutputTokens
	}
	if duration, err := strconv.Atoi(strings.TrimSpace(input.Config.VideoSeconds)); err == nil && duration > 0 {
		request.Duration = duration
	}
	if count, err := strconv.Atoi(strings.TrimSpace(input.Config.Count)); err == nil && count > 0 {
		request.ImageCount = count
	}
	request.Output = protocol.OutputOptions{
		Count: request.ImageCount, Duration: request.Duration, AspectRatio: request.AspectRatio,
		Resolution: request.Resolution, Quality: request.Quality, GenerateAudio: request.GenerateAudio,
		Watermark: request.Watermark, Format: input.Config.AudioFormat,
	}
	if input.Mode == "video" {
		creatingDraft, _ := input.Metadata["videoDraft"].(bool)
		draftTaskID := generationsvc.MetadataString(input.Metadata, "videoDraftProviderTaskId")
		if draftTaskID != "" {
			creatingDraft = false
		}
		if creatingDraft || draftTaskID != "" {
			request.VideoDraft = &protocol.VideoDraftRequest{Create: creatingDraft, TaskID: draftTaskID}
			if creatingDraft {
				if referenceOnly, _ := input.Metadata["videoDraftReferenceOnly"].(bool); referenceOnly {
					// 仅参考素材生样片时清空前端占位提示词，避免污染上游画面。
					request.Prompt = ""
				}
			}
			if draftTaskID != "" {
				// 样片升成片仅透传 Model、Resolution、Output.Resolution 与 VideoDraft.TaskID，
				// 裁剪原样片提示词、参考素材、时长、画幅及开关，对齐火山方舟 Seedance 2.5 协议校验。
				request.Prompt = ""
				request.Inputs = nil
				request.Images = nil
				request.Videos = nil
				request.Audios = nil
				request.Duration = 0
				request.AspectRatio = ""
				request.GenerateAudio = false
				request.Watermark = false
				request.Output = protocol.OutputOptions{Resolution: request.Resolution}
				delete(request.Extra, "videoSeconds")
			}
		}
	}
	request.ProviderOptions = make(map[string]map[string]any)
	if configured, ok := input.Metadata["providerOptions"].(map[string]any); ok && input.ImageParameters == nil {
		for namespace, raw := range configured {
			if options, ok := raw.(map[string]any); ok {
				sanitized := cloneSanitizedProviderOptions(options)
				if len(sanitized) > 0 {
					request.ProviderOptions[strings.TrimSpace(namespace)] = sanitized
				}
			}
		}
	}
	if input.Mode == "image" && input.Config.InterfaceType == "grok-image" {
		options := make(map[string]any)
		for name, value := range request.ProviderOptions[input.Config.InterfaceType] {
			options[name] = value
		}
		if responseFormat := generationsvc.GrokImageResponseFormat(input.ImageCapability); responseFormat != "" {
			options["response_format"] = responseFormat
		} else {
			delete(options, "response_format")
		}
		if len(options) > 0 {
			request.ProviderOptions[input.Config.InterfaceType] = options
		} else {
			delete(request.ProviderOptions, input.Config.InterfaceType)
		}
	}
	if input.Mode == "image" && input.Config.InterfaceType == "openai-image" {
		options := make(map[string]any)
		for name, value := range request.ProviderOptions[input.Config.InterfaceType] {
			options[name] = value
		}
		if responseFormat := generationsvc.ConfiguredImageResponseFormat(input.ImageCapability); responseFormat != "" {
			options["response_format"] = responseFormat
		} else {
			delete(options, "response_format")
		}
		if len(options) > 0 {
			request.ProviderOptions[input.Config.InterfaceType] = options
		} else {
			delete(request.ProviderOptions, input.Config.InterfaceType)
		}
	}
	return request
}

// cloneSanitizedProviderOptions 深拷贝单协议 namespace 选项，避免原地变异元数据，
// 并兜底剔除 draft / draft_task_id，确保样片控制权严格归属宿主 request.VideoDraft 单源。
func cloneSanitizedProviderOptions(options map[string]any) map[string]any {
	out := make(map[string]any, len(options))
	for key, value := range options {
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "draft", "draft_task_id":
			continue
		default:
			out[key] = deepCloneOptionValue(value)
		}
	}
	return out
}

func deepCloneOptionValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		copied := make(map[string]any, len(typed))
		for k, v := range typed {
			copied[k] = deepCloneOptionValue(v)
		}
		return copied
	case []any:
		copied := make([]any, len(typed))
		for i, item := range typed {
			copied[i] = deepCloneOptionValue(item)
		}
		return copied
	default:
		return value
	}
}

func protocolTextMessageContent(content any) (any, bool) {
	switch typed := content.(type) {
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return nil, false
		}
		return text, true
	case []any:
		if len(typed) == 0 {
			return nil, false
		}
		return typed, true
	default:
		return nil, false
	}
}

func protocolImageReferences(input channelsvc.Input) []protocol.MediaReference {
	if input.Mode == "video" {
		return protocolVideoImageReferences(input)
	}
	result := make([]protocol.MediaReference, 0, len(input.ReferenceImages)+1)
	for index, value := range input.ReferenceImages {
		item := protocolMediaReference(value, "image", index)
		item.Role = "reference_image"
		if input.Mode == "image" {
			item.Role = "edit_source"
		}
		if item.URL != "" || item.DataURL != "" {
			result = append(result, item)
		}
	}
	if input.Mask != nil {
		mask := protocolMediaReference(*input.Mask, "image", len(result))
		mask.Role = "mask"
		if mask.URL != "" || mask.DataURL != "" {
			result = append(result, mask)
		}
	}
	return result
}

func protocolVideoImageReferences(input channelsvc.Input) []protocol.MediaReference {
	result := make([]protocol.MediaReference, 0, len(input.ReferenceImages))
	fallbackRole := ""
	if generationsvc.MetadataString(input.Metadata, "videoStartFrameNodeId") != "" || generationsvc.MetadataString(input.Metadata, "videoEndFrameNodeId") != "" {
		fallbackRole = "reference_image"
	} else if len(input.ReferenceImages) == 1 && ProtocolVideoOperation(input) == "image_to_video" {
		fallbackRole = "first_frame"
	}
	for index, value := range input.ReferenceImages {
		item := protocolMediaReference(value, "image", index)
		item.Role = protocolReferenceRole(value.Role, "image", VideoImageRoleOrDefault(input, value, fallbackRole))
		if item.URL != "" || item.DataURL != "" {
			result = append(result, item)
		}
	}
	return result
}

func protocolMediaReferences(values []channelsvc.Media, kind string) []protocol.MediaReference {
	result := make([]protocol.MediaReference, 0, len(values))
	for index, value := range values {
		item := protocolMediaReference(value, kind, index)
		item.Role = protocolReferenceRole(value.Role, kind, "reference_"+kind)
		if item.URL != "" || item.DataURL != "" {
			result = append(result, item)
		}
	}
	return result
}

func protocolReferenceRole(role, kind, inferred string) string {
	if role == "reference" {
		return kernel.FirstNonBlankRaw(inferred, "reference_"+kind)
	}
	return kernel.FirstNonBlankRaw(role, inferred)
}

func protocolMediaReference(value channelsvc.Media, kind string, order int) protocol.MediaReference {
	metadata := map[string]any{"bytes": value.Bytes, "width": value.Width, "height": value.Height, "storageKey": strings.TrimSpace(value.StorageKey)}
	if kind != "image" || value.DurationMs > 0 {
		metadata["durationMs"] = value.DurationMs
	}
	return protocol.MediaReference{
		ID: strings.TrimSpace(value.ID), URL: strings.TrimSpace(value.URL), DataURL: strings.TrimSpace(value.DataURL),
		Kind: kind, MIMEType: kernel.FirstNonBlankRaw(strings.TrimSpace(value.MimeType), strings.TrimSpace(value.Type)), Name: strings.TrimSpace(value.Name), Order: order,
		Metadata: metadata,
	}
}
