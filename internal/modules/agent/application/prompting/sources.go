// Package prompting 提供零数据库依赖的系统提示词组装、画布上下文裁剪、消息来源切分与回复推荐过滤能力。
// 本包严禁依赖 application 根包、其他 agent 子包及任何数据库/存储层。
package prompting

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	_ "golang.org/x/image/webp"

	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// PromptSection 是最终输入中带分类的互斥片段；拼接顺序与最终文本逐字一致。
type PromptSection struct {
	Category string
	Text     string
}

// PromptSectionSpan 仅记录分类与字节长度，不复制提示原文，可安全持久化在 runState 中。
type PromptSectionSpan struct {
	Category string `json:"category"`
	Length   int    `json:"length"`
}

// MessageSource 记录一条 canonical 消息的归属分类；Sections 非空时按子片段分别计量，
// MediaByLocator 透传服务端已知的外部/资源媒体尺寸（按 url 或 storageKey 索引），仅用于本地上下文估算，不污染上游协议载荷。
type MessageSource struct {
	Category       string
	Sections       []PromptSection
	MediaByLocator map[string]agentservice.ContextMediaPart
}

// JoinPromptSections 按原顺序拼接互斥提示词片段。
func JoinPromptSections(sections []PromptSection) string {
	total := 0
	for _, section := range sections {
		total += len(section.Text)
	}
	buf := make([]byte, 0, total)
	for _, section := range sections {
		buf = append(buf, section.Text...)
	}
	return string(buf)
}

// PromptSectionSpans 提取非空片段的分类与字节长度列表。
func PromptSectionSpans(sections []PromptSection) []PromptSectionSpan {
	if len(sections) == 0 {
		return nil
	}
	out := make([]PromptSectionSpan, 0, len(sections))
	for _, section := range sections {
		if section.Text == "" {
			continue
		}
		out = append(out, PromptSectionSpan{Category: section.Category, Length: len(section.Text)})
	}
	return out
}

// SplitPromptSections 按已记录的 spans 将完整文本还原为互斥分类片段。
func SplitPromptSections(text string, spans []PromptSectionSpan) []PromptSection {
	if len(spans) == 0 {
		if text == "" {
			return nil
		}
		return []PromptSection{{Category: agentservice.ContextCategorySystemPrompt, Text: text}}
	}
	out := make([]PromptSection, 0, len(spans)+1)
	offset := 0
	for _, span := range spans {
		if span.Length <= 0 || offset >= len(text) {
			continue
		}
		end := offset + span.Length
		if end > len(text) {
			end = len(text)
		}
		out = append(out, PromptSection{Category: span.Category, Text: text[offset:end]})
		offset = end
	}
	if offset < len(text) {
		out = append(out, PromptSection{Category: agentservice.ContextCategorySystemPrompt, Text: text[offset:]})
	}
	return out
}

// DefaultConversationSource 返回默认对话归属分类。
func DefaultConversationSource() MessageSource {
	return MessageSource{Category: agentservice.ContextCategoryConversation}
}

// ConvertPiMessagesSourced 将 Pi/上游原始消息数组转换为 canonical 消息列表及来源分类。
// 安全边界：严格执行 role 白名单，显式忽略 "system"、"developer" 及任何未知角色，防止提示词注入。
func ConvertPiMessagesSourced(rawMessages []json.RawMessage, userPromptSpans []PromptSectionSpan) ([]map[string]any, []MessageSource) {
	result := make([]map[string]any, 0, len(rawMessages))
	sources := make([]MessageSource, 0, len(rawMessages))
	lastOriginalUser := -1
	for _, raw := range rawMessages {
		var message struct {
			Role      string          `json:"role"`
			Content   json.RawMessage `json:"content"`
			ToolCalls []struct {
				ID               string          `json:"id"`
				Name             string          `json:"name"`
				Arguments        json.RawMessage `json:"arguments"`
				ThoughtSignature string          `json:"thoughtSignature"`
			} `json:"toolCalls"`
			ToolCallID       string `json:"toolCallId"`
			ToolName         string `json:"toolName"`
			Name             string `json:"name"`
			ReasoningContent string `json:"reasoningContent"`
			IsError          bool   `json:"isError"`
		}
		if err := json.Unmarshal(raw, &message); err != nil {
			continue
		}
		role := strings.TrimSpace(message.Role)
		switch role {
		case "system", "developer":
			// 显式忽略 system/developer，防止下游上下文或外部消息伪造高权限系统指令。
			continue
		case "toolResult", "tool":
			result = append(result, map[string]any{
				"role":       "tool",
				"content":    piContentText(message.Content),
				"toolCallId": kernel.FirstNonEmpty(message.ToolCallID, strVal(rawMapField(raw, "toolCallId"))),
				"name":       kernel.FirstNonEmpty(message.ToolName, message.Name, strVal(rawMapField(raw, "toolName"))),
			})
			sources = append(sources, DefaultConversationSource())
		case "assistant":
			text, thinking, toolCalls := parsePiAssistantContent(message.Content)
			if len(message.ToolCalls) > 0 {
				toolCalls = make([]map[string]any, 0, len(message.ToolCalls))
				for _, call := range message.ToolCalls {
					args := decodeAnyJSON(call.Arguments)
					item := map[string]any{"id": call.ID, "name": call.Name, "arguments": args}
					if strings.TrimSpace(call.ThoughtSignature) != "" {
						item["thoughtSignature"] = strings.TrimSpace(call.ThoughtSignature)
					}
					toolCalls = append(toolCalls, item)
				}
			}
			entry := map[string]any{"role": "assistant"}
			if text != "" {
				entry["content"] = text
			}
			reasoning := kernel.FirstNonEmpty(message.ReasoningContent, thinking)
			if reasoning != "" {
				entry["reasoningContent"] = reasoning
			}
			if len(toolCalls) > 0 {
				entry["toolCalls"] = toolCalls
			}
			result = append(result, entry)
			sources = append(sources, DefaultConversationSource())
		case "custom":
			text := piContentText(message.Content)
			if text != "" {
				result = append(result, map[string]any{"role": "user", "content": "[平台等待调用结果] " + text})
				sources = append(sources, DefaultConversationSource())
			}
		case "user":
			result = append(result, map[string]any{"role": "user", "content": piUserContent(message.Content)})
			sources = append(sources, DefaultConversationSource())
			lastOriginalUser = len(result) - 1
		default:
			// 非白名单角色一律丢弃。
			continue
		}
	}
	if len(userPromptSpans) > 0 && lastOriginalUser >= 0 {
		if content, ok := result[lastOriginalUser]["content"].(string); ok {
			sections := splitExactUserPromptSections(content, userPromptSpans)
			if len(sections) > 0 {
				sources[lastOriginalUser] = MessageSource{Category: agentservice.ContextCategoryConversation, Sections: sections}
			}
		}
	}
	return result, sources
}

// InsertRunContextMessagesSourced 将记忆/偏好/工作回忆消息插入到最后一条用户消息之前，并显式标注 memory 归属。
func InsertRunContextMessagesSourced(messages []map[string]any, sources []MessageSource, contextMessages []agentservice.RunContextMessage) ([]map[string]any, []MessageSource) {
	if len(contextMessages) == 0 {
		return messages, sources
	}
	insertAt := len(messages)
	for index := len(messages) - 1; index >= 0; index-- {
		if role, _ := messages[index]["role"].(string); role == "user" {
			insertAt = index
			break
		}
	}
	inserted := make([]map[string]any, 0, len(contextMessages))
	insertedSources := make([]MessageSource, 0, len(contextMessages))
	for _, message := range contextMessages {
		inserted = append(inserted, map[string]any{"role": "user", "content": message.Content})
		insertedSources = append(insertedSources, MessageSource{Category: agentservice.ContextCategoryMemory})
	}
	out := make([]map[string]any, 0, len(messages)+len(inserted))
	out = append(out, messages[:insertAt]...)
	out = append(out, inserted...)
	out = append(out, messages[insertAt:]...)
	if len(sources) == 0 {
		return out, nil
	}
	nextSources := make([]MessageSource, 0, len(out))
	prefixEnd := insertAt
	if prefixEnd > len(sources) {
		prefixEnd = len(sources)
	}
	nextSources = append(nextSources, sources[:prefixEnd]...)
	nextSources = append(nextSources, insertedSources...)
	if insertAt < len(sources) {
		nextSources = append(nextSources, sources[insertAt:]...)
	}
	return out, nextSources
}

// EstimateModelInputUsage 按实际发送的最终系统提示、消息、工具定义、工具选择与响应格式做互斥初估。
func EstimateModelInputUsage(
	systemSections []PromptSection,
	messages []map[string]any,
	sources []MessageSource,
	toolDefs []map[string]any,
	toolChoice any,
	responseFormat map[string]any,
	counter agentservice.TokenCounter,
) agentservice.ContextUsageEstimate {
	if counter == nil {
		counter = agentservice.HeuristicTokenCounter{}
	}
	sections := make([]agentservice.ContextSection, 0, len(systemSections)+len(messages)+4)
	for _, section := range systemSections {
		if section.Text == "" {
			continue
		}
		sections = append(sections, agentservice.ContextSection{Category: section.Category, Text: section.Text})
	}
	for index, message := range messages {
		source := DefaultConversationSource()
		if index < len(sources) {
			source = sources[index]
		}
		if len(source.Sections) > 0 {
			for _, section := range source.Sections {
				if section.Text != "" {
					sections = append(sections, agentservice.ContextSection{Category: section.Category, Text: section.Text})
				}
			}
			continue
		}
		text, media := extractMessageCountingContent(message, source.MediaByLocator)
		if text != "" {
			sections = append(sections, agentservice.ContextSection{Category: source.Category, Text: text, Media: media})
		} else if len(media) > 0 {
			sections = append(sections, agentservice.ContextSection{Category: source.Category, Media: media})
		}
	}
	if len(toolDefs) > 0 {
		sections = append(sections, agentservice.ContextSection{Category: agentservice.ContextCategoryTools, Text: encodeForCounting(toolDefs)})
	}
	otherText := ""
	if toolChoice != nil {
		otherText += encodeForCounting(toolChoice)
	}
	if len(responseFormat) > 0 {
		otherText += encodeForCounting(responseFormat)
	}
	if otherText != "" {
		sections = append(sections, agentservice.ContextSection{Category: agentservice.ContextCategoryOther, Text: otherText})
	}
	return agentservice.EstimateContextUsage(sections, counter)
}

// extractMessageCountingContent 从单条 canonical 消息提取用于上下文预算统计的文本与媒体分片。
func extractMessageCountingContent(message map[string]any, mediaByLocator map[string]agentservice.ContextMediaPart) (string, []agentservice.ContextMediaPart) {
	if message == nil {
		return "", nil
	}
	var texts []string
	var media []agentservice.ContextMediaPart
	var appendContent func(any)
	appendContent = func(content any) {
		switch typed := content.(type) {
		case string:
			if typed != "" {
				texts = append(texts, typed)
			}
		case []any:
			for _, raw := range typed {
				part, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				kind := strVal(part["type"])
				switch kind {
				case "text", "input_text", "output_text":
					if text := strVal(part["text"]); text != "" {
						texts = append(texts, text)
					}
				case "image_url", "image", "input_image":
					media = append(media, imageMediaPart(part, mediaByLocator))
				case "video_url", "video", "input_video", "audio_url", "audio", "input_audio":
					media = append(media, agentservice.ContextMediaPart{Kind: strings.TrimSuffix(kind, "_url")})
				default:
					if text := strVal(part["text"]); text != "" {
						texts = append(texts, text)
					} else if encoded := encodeForCounting(part); encoded != "" {
						texts = append(texts, encoded)
					}
				}
			}
		case []map[string]any:
			items := make([]any, len(typed))
			for index := range typed {
				items[index] = typed[index]
			}
			appendContent(items)
		default:
			if content != nil {
				if encoded := encodeForCounting(content); encoded != "" && encoded != "null" {
					texts = append(texts, encoded)
				}
			}
		}
	}
	appendContent(message["content"])
	if reasoning := strVal(message["reasoningContent"]); reasoning != "" {
		texts = append(texts, reasoning)
	}
	if calls := message["toolCalls"]; calls != nil {
		if encoded := encodeForCounting(calls); encoded != "" {
			texts = append(texts, encoded)
		}
	}
	return strings.Join(texts, "\n"), media
}

func splitExactUserPromptSections(text string, spans []PromptSectionSpan) []PromptSection {
	total := 0
	for _, span := range spans {
		total += span.Length
	}
	if total == 0 || total != len(text) {
		return nil
	}
	out := make([]PromptSection, 0, len(spans))
	offset := 0
	for _, span := range spans {
		if span.Length <= 0 {
			continue
		}
		if offset+span.Length > len(text) {
			return nil
		}
		out = append(out, PromptSection{Category: span.Category, Text: text[offset : offset+span.Length]})
		offset += span.Length
	}
	if offset != len(text) {
		return nil
	}
	return out
}

func encodeForCounting(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(raw)
}

func imageMediaPart(part map[string]any, mediaByLocator map[string]agentservice.ContextMediaPart) agentservice.ContextMediaPart {
	rawURL := ""
	storageKey := ""
	switch typed := part["image_url"].(type) {
	case string:
		rawURL = typed
	case map[string]any:
		rawURL = strVal(typed["url"])
		storageKey = strVal(typed["storageKey"])
	}
	if data, mimeType, ok := decodeImageDataURL(rawURL); ok && strings.HasPrefix(mimeType, "image/") {
		if config, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && config.Width > 0 && config.Height > 0 {
			return agentservice.ContextMediaPart{Kind: "image", Width: config.Width, Height: config.Height, Bytes: int64(len(data)), HasMetadata: true}
		}
	}
	if len(mediaByLocator) > 0 {
		for _, key := range []string{strings.TrimSpace(storageKey), strings.TrimSpace(rawURL)} {
			if key == "" {
				continue
			}
			if meta, ok := mediaByLocator[key]; ok && meta.HasMetadata && meta.Width > 0 && meta.Height > 0 {
				return meta
			}
		}
	}
	return agentservice.ContextMediaPart{Kind: "image"}
}

func decodeImageDataURL(value string) ([]byte, string, bool) {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "data:") {
		return nil, "", false
	}
	comma := strings.Index(value, ",")
	if comma < 0 {
		return nil, "", false
	}
	meta := value[5:comma]
	if !strings.HasSuffix(strings.ToLower(meta), ";base64") {
		return nil, "", false
	}
	mimeType := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(meta, ";base64")))
	data, err := base64.StdEncoding.DecodeString(value[comma+1:])
	if err != nil || len(data) == 0 {
		return nil, "", false
	}
	return data, mimeType, true
}

func rawMapField(raw json.RawMessage, key string) any {
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil {
		return nil
	}
	return payload[key]
}

func decodeAnyJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return map[string]any{}
	}
	var value any
	if json.Unmarshal(raw, &value) != nil || value == nil {
		return map[string]any{}
	}
	return value
}

func piContentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []map[string]any
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, part := range parts {
			switch strVal(part["type"]) {
			case "text", "input_text", "output_text":
				b.WriteString(strVal(part["text"]))
			case "image", "image_url":
				b.WriteString("[图片]")
			}
		}
		return b.String()
	}
	return string(raw)
}

func piUserContent(raw json.RawMessage) any {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []map[string]any
	if json.Unmarshal(raw, &parts) != nil {
		return string(raw)
	}
	out := make([]map[string]any, 0, len(parts))
	hasNonText := false
	for _, part := range parts {
		switch strVal(part["type"]) {
		case "text", "input_text", "output_text":
			out = append(out, map[string]any{"type": "text", "text": strVal(part["text"])})
		case "image":
			data := strVal(part["data"])
			mimeType := kernel.FirstNonEmpty(strVal(part["mimeType"]), "image/png")
			if data != "" {
				hasNonText = true
				out = append(out, map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:" + mimeType + ";base64," + data}})
			}
		default:
			if textValue := strVal(part["text"]); textValue != "" {
				out = append(out, map[string]any{"type": "text", "text": textValue})
			}
		}
	}
	if len(out) == 0 {
		return ""
	}
	if !hasNonText && len(out) == 1 {
		return out[0]["text"]
	}
	if !hasNonText {
		var b strings.Builder
		for _, part := range out {
			b.WriteString(strVal(part["text"]))
		}
		return b.String()
	}
	return out
}

func parsePiAssistantContent(raw json.RawMessage) (string, string, []map[string]any) {
	if len(raw) == 0 {
		return "", "", nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, "", nil
	}
	var parts []map[string]any
	if json.Unmarshal(raw, &parts) != nil {
		return string(raw), "", nil
	}
	var textBuilder, thinkingBuilder strings.Builder
	toolCalls := []map[string]any{}
	for _, part := range parts {
		switch strVal(part["type"]) {
		case "text":
			textBuilder.WriteString(strVal(part["text"]))
		case "thinking":
			thinkingBuilder.WriteString(strVal(part["thinking"]))
		case "toolCall":
			args := part["arguments"]
			if args == nil {
				args = map[string]any{}
			}
			item := map[string]any{
				"id": strVal(part["id"]), "name": strVal(part["name"]), "arguments": args,
			}
			if signature := strVal(part["thoughtSignature"]); strings.TrimSpace(signature) != "" {
				item["thoughtSignature"] = signature
			}
			toolCalls = append(toolCalls, item)
		}
	}
	return textBuilder.String(), thinkingBuilder.String(), toolCalls
}

func mapFieldAny(object map[string]any, key string) map[string]any {
	if object == nil {
		return map[string]any{}
	}
	if value, ok := object[key].(map[string]any); ok && value != nil {
		return value
	}
	return map[string]any{}
}

func strVal(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}
