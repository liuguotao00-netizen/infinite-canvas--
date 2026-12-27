package application

import (
	"maps"
	"strings"

	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
)

// directTextResolvedInput 在入口一次性将 DirectTextStepRequest 的强类型字段（或兼容 Input map）
// 解析为强类型结构；彻底消除内部整包 JSON 往返与伪造虚拟 Task。
type directTextResolvedInput struct {
	Operation       string
	Prompt          string
	SystemPrompt    string
	Messages        []channelsvc.TextMessage
	RawMessages     any
	Tools           []map[string]any
	ToolChoice      any
	ResponseFormat  map[string]any
	PromptCacheKey  string
	MaxOutputTokens int
	Metadata        map[string]any
	TextOptions     channelsvc.TextOptions
	BaseConfig      map[string]any
	ReferenceImages []channelsvc.Media
	ReferenceVideos []channelsvc.Media
	ReferenceAudios []channelsvc.Media
	Mask            *channelsvc.Media
	RawRefImages    any
	RawRefVideos    any
	RawRefAudios    any
	RawMask         any
}

// resolveDirectTextInput 一次性将强类型请求字段（或兼容 Input map）归一为强类型结构，绝不做整包 JSON 往返。
func resolveDirectTextInput(req generationdto.DirectTextStepRequest, operation string) (*directTextResolvedInput, error) {
	rawInput := req.Input
	baseConfig := make(map[string]any)
	if rawInput != nil {
		if cfg, ok := rawInput["config"].(map[string]any); ok {
			maps.Copy(baseConfig, cfg)
		}
	}
	if len(req.Config) > 0 {
		maps.Copy(baseConfig, req.Config)
	}
	if ch := strings.TrimSpace(req.ChannelID); ch != "" && generationsvc.TaskConfigString(baseConfig, "channelId") == "" {
		baseConfig["channelId"] = ch
	}
	if m := strings.TrimSpace(req.Model); m != "" && generationsvc.TaskConfigString(baseConfig, "model") == "" {
		baseConfig["model"] = m
	}

	thinkingLevel := strings.TrimSpace(req.ThinkingLevel)
	if thinkingLevel == "" && req.TextOptions != nil {
		thinkingLevel = strings.TrimSpace(req.TextOptions.ThinkingLevel)
	}
	if thinkingLevel == "" && rawInput != nil {
		if opts, ok := rawInput["textOptions"].(map[string]any); ok {
			thinkingLevel = strings.TrimSpace(stringValueAny(opts["thinkingLevel"]))
		}
	}

	prompt := req.Prompt
	if prompt == "" && rawInput != nil {
		prompt, _ = rawInput["prompt"].(string)
	}
	systemPrompt := req.SystemPrompt
	if systemPrompt == "" && rawInput != nil {
		systemPrompt, _ = rawInput["systemPrompt"].(string)
	}
	promptCacheKey := strings.TrimSpace(req.PromptCacheKey)
	if promptCacheKey == "" && rawInput != nil {
		promptCacheKey = strings.TrimSpace(stringValueAny(rawInput["promptCacheKey"]))
	}
	maxOutputTokens := req.MaxOutputTokens
	if maxOutputTokens <= 0 && rawInput != nil {
		if v, ok := directFactInt64(rawInput["maxOutputTokens"]); ok && v > 0 {
			maxOutputTokens = int(v)
		}
	}

	var messages []channelsvc.TextMessage
	var rawMessages any
	if len(req.Messages) > 0 {
		messages = directTextMessagesToChannel(req.Messages)
		rawMessages = messages
	} else if rawInput != nil && rawInput["messages"] != nil {
		rawMessages = rawInput["messages"]
		messages = parseDirectMessagesAny(rawInput["messages"])
	}

	tools := req.Tools
	if len(tools) == 0 && rawInput != nil && rawInput["tools"] != nil {
		tools = parseDirectToolsAny(rawInput["tools"])
	}
	toolChoice := req.ToolChoice
	if toolChoice == nil && rawInput != nil {
		toolChoice = rawInput["toolChoice"]
	}
	responseFormat := req.ResponseFormat
	if len(responseFormat) == 0 && rawInput != nil {
		if rf, ok := rawInput["responseFormat"].(map[string]any); ok {
			responseFormat = rf
		}
	}
	metadata := req.Metadata
	if len(metadata) == 0 && rawInput != nil {
		if md, ok := rawInput["metadata"].(map[string]any); ok {
			metadata = md
		}
	}

	out := &directTextResolvedInput{
		Operation:       operation,
		Prompt:          prompt,
		SystemPrompt:    systemPrompt,
		Messages:        messages,
		RawMessages:     rawMessages,
		Tools:           tools,
		ToolChoice:      toolChoice,
		ResponseFormat:  responseFormat,
		PromptCacheKey:  promptCacheKey,
		MaxOutputTokens: maxOutputTokens,
		Metadata:        metadata,
		TextOptions:     channelsvc.TextOptions{ThinkingLevel: thinkingLevel},
		BaseConfig:      baseConfig,
	}
	if rawInput != nil {
		out.RawRefImages = rawInput["referenceImages"]
		out.RawRefVideos = rawInput["referenceVideos"]
		out.RawRefAudios = rawInput["referenceAudios"]
		out.RawMask = rawInput["mask"]
		out.ReferenceImages = parseDirectMediaSliceAny(rawInput["referenceImages"])
		out.ReferenceVideos = parseDirectMediaSliceAny(rawInput["referenceVideos"])
		out.ReferenceAudios = parseDirectMediaSliceAny(rawInput["referenceAudios"])
		out.Mask = parseDirectMediaAny(rawInput["mask"])
	}
	return out, nil
}

// toRouteInputMap 构造用于渠道选路与能力校验的轻量控制面 map：仅浅拷贝小 config map，共享大字段引用，零 JSON 往返。
func (in *directTextResolvedInput) toRouteInputMap(stripRouteKeys bool) map[string]any {
	cfg := make(map[string]any, len(in.BaseConfig))
	maps.Copy(cfg, in.BaseConfig)
	if stripRouteKeys {
		for _, key := range []string{
			"channelId", "channelModelKey", "model", "providerModelKey", "interfaceType",
			"protocolRelease", "priceRevision", "profileRevision", "priceTierId", "capabilityConfig",
		} {
			delete(cfg, key)
		}
	}
	m := map[string]any{
		"mode":      "text",
		"operation": in.Operation,
		"config":    cfg,
	}
	if in.Prompt != "" {
		m["prompt"] = in.Prompt
	}
	if in.SystemPrompt != "" {
		m["systemPrompt"] = in.SystemPrompt
	}
	if in.RawMessages != nil {
		m["messages"] = in.RawMessages
	}
	if len(in.Tools) > 0 {
		m["tools"] = in.Tools
	}
	if in.ToolChoice != nil {
		m["toolChoice"] = in.ToolChoice
	}
	if len(in.ResponseFormat) > 0 {
		m["responseFormat"] = in.ResponseFormat
	}
	if in.TextOptions.ThinkingLevel != "" {
		m["textOptions"] = map[string]any{"thinkingLevel": in.TextOptions.ThinkingLevel}
	}
	if in.PromptCacheKey != "" {
		m["promptCacheKey"] = in.PromptCacheKey
	}
	if in.MaxOutputTokens > 0 {
		m["maxOutputTokens"] = in.MaxOutputTokens
	}
	if len(in.Metadata) > 0 {
		m["metadata"] = in.Metadata
	}
	if in.RawRefImages != nil {
		m["referenceImages"] = in.RawRefImages
	}
	if in.RawRefVideos != nil {
		m["referenceVideos"] = in.RawRefVideos
	}
	if in.RawRefAudios != nil {
		m["referenceAudios"] = in.RawRefAudios
	}
	if in.RawMask != nil {
		m["mask"] = in.RawMask
	}
	return m
}

// toChannelInput 直接构造强类型 channelsvc.Input；对含多媒体分片的消息做轻量指针壳浅拷贝防媒体水合污染原调用方。
func (in *directTextResolvedInput) toChannelInput(resolvedConfig map[string]any) channelsvc.Input {
	cfg := channelsvc.Config{
		ChannelID:        generationsvc.TaskConfigString(resolvedConfig, "channelId"),
		ChannelModelKey:  generationsvc.TaskConfigString(resolvedConfig, "channelModelKey"),
		PriceTierID:      generationsvc.TaskConfigString(resolvedConfig, "priceTierId"),
		ProviderModelKey: generationsvc.TaskConfigString(resolvedConfig, "providerModelKey"),
		APIFormat:        generationsvc.TaskConfigString(resolvedConfig, "apiFormat"),
		InterfaceType:    generationsvc.TaskConfigString(resolvedConfig, "interfaceType"),
		Model:            generationsvc.TaskConfigString(resolvedConfig, "model"),
		Count:            generationsvc.TaskConfigString(resolvedConfig, "count"),
		SystemPrompt:     generationsvc.TaskConfigString(resolvedConfig, "systemPrompt"),
	}
	var messages []channelsvc.TextMessage
	if len(in.Messages) > 0 {
		messages = make([]channelsvc.TextMessage, len(in.Messages))
		for i, msg := range in.Messages {
			msg.Content = shallowCloneMediaPartsIfNeeded(msg.Content)
			messages[i] = msg
		}
	}
	var refImages, refVideos, refAudios []channelsvc.Media
	if len(in.ReferenceImages) > 0 {
		refImages = append([]channelsvc.Media(nil), in.ReferenceImages...)
	}
	if len(in.ReferenceVideos) > 0 {
		refVideos = append([]channelsvc.Media(nil), in.ReferenceVideos...)
	}
	if len(in.ReferenceAudios) > 0 {
		refAudios = append([]channelsvc.Media(nil), in.ReferenceAudios...)
	}
	var mask *channelsvc.Media
	if in.Mask != nil {
		copied := *in.Mask
		mask = &copied
	}
	return channelsvc.Input{
		Mode:            "text",
		Operation:       in.Operation,
		Prompt:          in.Prompt,
		Config:          cfg,
		ReferenceImages: refImages,
		ReferenceVideos: refVideos,
		ReferenceAudios: refAudios,
		Messages:        messages,
		SystemPrompt:    in.SystemPrompt,
		Tools:           in.Tools,
		ToolChoice:      in.ToolChoice,
		ResponseFormat:  in.ResponseFormat,
		PromptCacheKey:  in.PromptCacheKey,
		Mask:            mask,
		Metadata:        in.Metadata,
		TextOptions:     in.TextOptions,
		MaxOutputTokens: in.MaxOutputTokens,
	}
}

func shallowCloneMediaPartsIfNeeded(content any) any {
	parts, ok := content.([]any)
	if !ok {
		return content
	}
	cloned := make([]any, len(parts))
	for i, raw := range parts {
		part, ok := raw.(map[string]any)
		if !ok {
			cloned[i] = raw
			continue
		}
		if _, isMedia := textMessageMediaKind(messagePartString(part["type"])); !isMedia {
			cloned[i] = raw
			continue
		}
		partCopy := make(map[string]any, len(part))
		for k, v := range part {
			if sub, ok := v.(map[string]any); ok {
				subCopy := make(map[string]any, len(sub))
				maps.Copy(subCopy, sub)
				partCopy[k] = subCopy
			} else {
				partCopy[k] = v
			}
		}
		cloned[i] = partCopy
	}
	return cloned
}

func directTextMessagesToChannel(src []generationdto.DirectTextMessage) []channelsvc.TextMessage {
	out := make([]channelsvc.TextMessage, len(src))
	for i, msg := range src {
		var calls []channelsvc.TextToolCall
		if len(msg.ToolCalls) > 0 {
			calls = make([]channelsvc.TextToolCall, len(msg.ToolCalls))
			for j, c := range msg.ToolCalls {
				calls[j] = channelsvc.TextToolCall{
					ID: c.ID, Name: c.Name, Arguments: c.Arguments, ThoughtSignature: c.ThoughtSignature,
				}
			}
		}
		out[i] = channelsvc.TextMessage{
			Role: msg.Role, Content: msg.Content, ToolCalls: calls,
			ToolCallID: msg.ToolCallID, Name: msg.Name,
			ReasoningContent: msg.ReasoningContent, ResponseItems: msg.ResponseItems,
		}
	}
	return out
}

func parseDirectMessagesAny(raw any) []channelsvc.TextMessage {
	switch typed := raw.(type) {
	case []channelsvc.TextMessage:
		return typed
	case []generationdto.DirectTextMessage:
		return directTextMessagesToChannel(typed)
	case []map[string]any:
		out := make([]channelsvc.TextMessage, 0, len(typed))
		for _, item := range typed {
			if msg, ok := parseDirectMessageMap(item); ok {
				out = append(out, msg)
			}
		}
		return out
	case []any:
		out := make([]channelsvc.TextMessage, 0, len(typed))
		for _, item := range typed {
			switch entry := item.(type) {
			case channelsvc.TextMessage:
				out = append(out, entry)
			case generationdto.DirectTextMessage:
				out = append(out, directTextMessagesToChannel([]generationdto.DirectTextMessage{entry})[0])
			case map[string]any:
				if msg, ok := parseDirectMessageMap(entry); ok {
					out = append(out, msg)
				}
			}
		}
		return out
	default:
		return nil
	}
}

func parseDirectMessageMap(m map[string]any) (channelsvc.TextMessage, bool) {
	if m == nil {
		return channelsvc.TextMessage{}, false
	}
	msg := channelsvc.TextMessage{
		Role:             stringValueAny(m["role"]),
		Content:          m["content"],
		ToolCallID:       stringValueAny(m["toolCallId"]),
		Name:             stringValueAny(m["name"]),
		ReasoningContent: stringValueAny(m["reasoningContent"]),
	}
	if rawCalls := m["toolCalls"]; rawCalls != nil {
		msg.ToolCalls = parseDirectMessageToolCalls(rawCalls)
	}
	if rawItems := m["responseItems"]; rawItems != nil {
		msg.ResponseItems = extractDirectResponseItems(rawItems)
	}
	return msg, true
}

func parseDirectMessageToolCalls(raw any) []channelsvc.TextToolCall {
	switch typed := raw.(type) {
	case []channelsvc.TextToolCall:
		return typed
	case []generationdto.DirectTextToolCall:
		out := make([]channelsvc.TextToolCall, len(typed))
		for i, c := range typed {
			out[i] = channelsvc.TextToolCall{ID: c.ID, Name: c.Name, Arguments: c.Arguments, ThoughtSignature: c.ThoughtSignature}
		}
		return out
	case []map[string]any:
		out := make([]channelsvc.TextToolCall, 0, len(typed))
		for _, item := range typed {
			out = append(out, channelsvc.TextToolCall{
				ID: stringValueAny(item["id"]), Name: stringValueAny(item["name"]),
				Arguments: item["arguments"], ThoughtSignature: stringValueAny(item["thoughtSignature"]),
			})
		}
		return out
	case []any:
		out := make([]channelsvc.TextToolCall, 0, len(typed))
		for _, rawItem := range typed {
			if item, ok := rawItem.(map[string]any); ok {
				out = append(out, channelsvc.TextToolCall{
					ID: stringValueAny(item["id"]), Name: stringValueAny(item["name"]),
					Arguments: item["arguments"], ThoughtSignature: stringValueAny(item["thoughtSignature"]),
				})
			}
		}
		return out
	default:
		return nil
	}
}

func parseDirectToolsAny(raw any) []map[string]any {
	switch typed := raw.(type) {
	case []map[string]any:
		return typed
	case []any:
		out := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if m, ok := item.(map[string]any); ok && m != nil {
				out = append(out, m)
			}
		}
		return out
	default:
		return nil
	}
}

func parseDirectMediaSliceAny(raw any) []channelsvc.Media {
	switch typed := raw.(type) {
	case []channelsvc.Media:
		return typed
	case []any:
		out := make([]channelsvc.Media, 0, len(typed))
		for _, item := range typed {
			if media := parseDirectMediaAny(item); media != nil {
				out = append(out, *media)
			}
		}
		return out
	case []map[string]any:
		out := make([]channelsvc.Media, 0, len(typed))
		for _, item := range typed {
			if media := parseDirectMediaAny(item); media != nil {
				out = append(out, *media)
			}
		}
		return out
	default:
		return nil
	}
}

func parseDirectMediaAny(raw any) *channelsvc.Media {
	if raw == nil {
		return nil
	}
	if m, ok := raw.(channelsvc.Media); ok {
		return &m
	}
	if m, ok := raw.(*channelsvc.Media); ok {
		return m
	}
	obj, ok := raw.(map[string]any)
	if !ok || obj == nil {
		return nil
	}
	bytesVal, _ := directFactInt64(obj["bytes"])
	widthVal, _ := directFactInt64(obj["width"])
	heightVal, _ := directFactInt64(obj["height"])
	durVal, _ := directFactInt64(obj["durationMs"])
	return &channelsvc.Media{
		ID:         stringValueAny(obj["id"]),
		Name:       stringValueAny(obj["name"]),
		Type:       stringValueAny(obj["type"]),
		Role:       stringValueAny(obj["role"]),
		DataURL:    stringValueAny(obj["dataUrl"]),
		URL:        stringValueAny(obj["url"]),
		StorageKey: stringValueAny(obj["storageKey"]),
		MimeType:   stringValueAny(obj["mimeType"]),
		Bytes:      bytesVal,
		Width:      int(widthVal),
		Height:     int(heightVal),
		DurationMs: durVal,
	}
}
