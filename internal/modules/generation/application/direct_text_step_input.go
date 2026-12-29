package application

import (
	"maps"
	"strings"

	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
)

// directTextResolvedInput 在入口一次性将强类型 DirectTextStepRequest 归一为内部执行结构；
// 彻底消除内部整包 JSON 往返与伪造虚拟 Task。
type directTextResolvedInput struct {
	Operation       string
	Prompt          string
	SystemPrompt    string
	Messages        []channelsvc.TextMessage
	Tools           []map[string]any
	ToolChoice      any
	ResponseFormat  map[string]any
	PromptCacheKey  string
	MaxOutputTokens int
	Metadata        map[string]any
	TextOptions     channelsvc.TextOptions
	BaseConfig      map[string]any
}

// resolveDirectTextInput 一次性将强类型 DirectTextStepRequest 归一为强类型结构，绝不做整包 JSON 往返。
func resolveDirectTextInput(req generationdto.DirectTextStepRequest, operation string) *directTextResolvedInput {
	baseConfig := make(map[string]any, len(req.Config)+2)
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

	var messages []channelsvc.TextMessage
	if len(req.Messages) > 0 {
		messages = directTextMessagesToChannel(req.Messages)
	}

	return &directTextResolvedInput{
		Operation:       operation,
		Prompt:          req.Prompt,
		SystemPrompt:    req.SystemPrompt,
		Messages:        messages,
		Tools:           req.Tools,
		ToolChoice:      req.ToolChoice,
		ResponseFormat:  req.ResponseFormat,
		PromptCacheKey:  strings.TrimSpace(req.PromptCacheKey),
		MaxOutputTokens: req.MaxOutputTokens,
		Metadata:        req.Metadata,
		TextOptions:     channelsvc.TextOptions{ThinkingLevel: thinkingLevel},
		BaseConfig:      baseConfig,
	}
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
	if len(in.Messages) > 0 {
		m["messages"] = in.Messages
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
	return channelsvc.Input{
		Mode:            "text",
		Operation:       in.Operation,
		Prompt:          in.Prompt,
		Config:          cfg,
		Messages:        messages,
		SystemPrompt:    in.SystemPrompt,
		Tools:           in.Tools,
		ToolChoice:      in.ToolChoice,
		ResponseFormat:  in.ResponseFormat,
		PromptCacheKey:  in.PromptCacheKey,
		Metadata:        in.Metadata,
		TextOptions:     in.TextOptions,
		MaxOutputTokens: in.MaxOutputTokens,
	}
}

func shallowCloneMediaPartsIfNeeded(content any) any {
	parts, ok := contentMediaParts(content)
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
