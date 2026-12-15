package service

import (
	"strconv"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
)

// protocolRequestFromInput 按已校验的 generation.Input 组装声明式请求。
// 图像参数只来自 Config.ImageParameters；admission 信封字段不会进入出站 map。
func protocolRequestFromInput(input generation.Input) protocol.GenerationRequest {
	resolution := strings.TrimSpace(input.Config.VQuality)
	if input.Mode == "image" {
		resolution = strings.TrimSpace(input.Config.ImageResolution)
	}
	if input.Mode == "video" {
		if input.VideoCapability != nil && !videoDurationSupported(input.VideoCapability) && input.VideoCapability.Processing == nil {
			input.Config.VideoSeconds = ""
		}
		if declared := videoResolutionNameRequest(input.VideoCapability, resolution); declared != "" {
			resolution = declared
		}
	}
	aspectRatio := input.Config.Size
	if input.Mode == "image" && strings.TrimSpace(input.Config.InterfaceType) == string(model.ChannelInterfaceOpenAIImage) {
		aspectRatio = normalizePixelSize(aspectRatio)
	}
	images := protocolImageReferences(input)
	if input.Mode == "video" && strings.TrimSpace(input.Config.InterfaceType) == string(model.ChannelInterfaceVolcengineArkSeedance25) {
		for _, image := range images {
			if image.Role == "first_frame" || image.Role == "last_frame" {
				aspectRatio = "adaptive"
				break
			}
		}
	}
	request := protocol.GenerationRequest{
		ImageParameters: protocolImageParameterValues(input.Config.ImageParameters),
		Capability:      protocol.Capability(input.Mode),
		Model:           input.Config.Model,
		Prompt:          input.Prompt,
		Instructions:    strings.TrimSpace(input.Config.SystemPrompt),
		Images:          images,
		Videos:          protocolMediaReferences(input.ReferenceVideos, "video"),
		Audios:          protocolMediaReferences(input.ReferenceAudios, "audio"),
		AspectRatio:     aspectRatio,
		Resolution:      resolution,
		Quality:         input.Config.Quality,
		GenerateAudio:   parseBool(input.Config.VideoGenerateAudio, false),
		Watermark:       parseBool(input.Config.VideoWatermark, false),
		Operation:       protocolVideoOperation(input),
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
	for _, message := range input.TextHistory {
		role := strings.ToLower(strings.TrimSpace(message.Role))
		if role != "user" && role != "assistant" && role != "system" {
			continue
		}
		content, ok := message.Content.(string)
		if !ok {
			continue
		}
		if content = strings.TrimSpace(content); content != "" {
			request.Messages = append(request.Messages, protocol.Message{Role: role, Content: content})
		}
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
	request.ProviderOptions = make(map[string]map[string]any)
	if configured, ok := input.Metadata["providerOptions"].(map[string]any); ok && input.Config.ImageParameters == nil {
		for namespace, raw := range configured {
			if options, ok := raw.(map[string]any); ok {
				request.ProviderOptions[strings.TrimSpace(namespace)] = options
			}
		}
	}
	if input.Mode == "image" && input.Config.InterfaceType == string(model.ChannelInterfaceGrokImage) {
		options := make(map[string]any)
		for name, value := range request.ProviderOptions[input.Config.InterfaceType] {
			options[name] = value
		}
		if responseFormat := grokImageResponseFormat(input.ImageCapability); responseFormat != "" {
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
	if input.Mode == "image" && input.Config.InterfaceType == string(model.ChannelInterfaceOpenAIImage) {
		options := make(map[string]any)
		for name, value := range request.ProviderOptions[input.Config.InterfaceType] {
			options[name] = value
		}
		if responseFormat := configuredImageResponseFormat(input.ImageCapability); responseFormat != "" {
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

func protocolImageParameterValues(values map[string]any) map[string]any {
	if values == nil {
		return nil
	}
	result := make(map[string]any, len(values))
	for name, value := range values {
		// size 走 AspectRatio，保留路由上已经换算好的像素尺寸。
		if name == "size" {
			continue
		}
		result[name] = value
	}
	return result
}

func protocolImageReferences(input generation.Input) []protocol.MediaReference {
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

func protocolVideoImageReferences(input generation.Input) []protocol.MediaReference {
	result := make([]protocol.MediaReference, 0, len(input.ReferenceImages))
	fallbackRole := ""
	if metadataString(input.Metadata, "videoStartFrameNodeId") != "" || metadataString(input.Metadata, "videoEndFrameNodeId") != "" {
		fallbackRole = "reference_image"
	} else if len(input.ReferenceImages) == 1 && protocolVideoOperation(input) == "image_to_video" {
		fallbackRole = "first_frame"
	}
	for index, value := range input.ReferenceImages {
		item := protocolMediaReference(value, "image", index)
		item.Role = protocolReferenceRole(value.Role, "image", videoImageRoleOrDefault(input, value, fallbackRole))
		if item.URL != "" || item.DataURL != "" {
			result = append(result, item)
		}
	}
	return result
}

func protocolMediaReferences(values []generation.Media, kind string) []protocol.MediaReference {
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
		return firstNonEmpty(inferred, "reference_"+kind)
	}
	return firstNonEmpty(role, inferred)
}

func protocolMediaReference(value generation.Media, kind string, order int) protocol.MediaReference {
	metadata := map[string]any{"bytes": value.Bytes, "width": value.Width, "height": value.Height, "storageKey": strings.TrimSpace(value.StorageKey)}
	if kind != "image" || value.DurationMs > 0 {
		metadata["durationMs"] = value.DurationMs
	}
	return protocol.MediaReference{
		ID: strings.TrimSpace(value.ID), URL: strings.TrimSpace(value.URL), DataURL: strings.TrimSpace(value.DataURL),
		Kind: kind, MIMEType: firstNonEmpty(strings.TrimSpace(value.MimeType), strings.TrimSpace(value.Type)), Name: strings.TrimSpace(value.Name), Order: order,
		Metadata: metadata,
	}
}
