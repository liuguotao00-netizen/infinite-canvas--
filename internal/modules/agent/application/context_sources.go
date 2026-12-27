package application

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	"mfncanvas/internal/modules/agent/service"
)

// promptSection 是最终输入中带分类的互斥片段；拼接顺序与最终文本逐字一致。
type promptSection struct {
	Category string
	Text     string
}

// promptSectionSpan 仅记录分类与字节长度，不复制提示原文，可安全持久化在 runState 中。
type promptSectionSpan struct {
	Category string `json:"category"`
	Length   int    `json:"length"`
}

func joinPromptSections(sections []promptSection) string {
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

func promptSectionSpans(sections []promptSection) []promptSectionSpan {
	if len(sections) == 0 {
		return nil
	}
	out := make([]promptSectionSpan, 0, len(sections))
	for _, section := range sections {
		if section.Text == "" {
			continue
		}
		out = append(out, promptSectionSpan{Category: section.Category, Length: len(section.Text)})
	}
	return out
}

func splitPromptSections(text string, spans []promptSectionSpan) []promptSection {
	if len(spans) == 0 {
		if text == "" {
			return nil
		}
		return []promptSection{{Category: service.ContextCategorySystemPrompt, Text: text}}
	}
	out := make([]promptSection, 0, len(spans)+1)
	offset := 0
	for _, span := range spans {
		if span.Length <= 0 || offset >= len(text) {
			continue
		}
		end := offset + span.Length
		if end > len(text) {
			end = len(text)
		}
		out = append(out, promptSection{Category: span.Category, Text: text[offset:end]})
		offset = end
	}
	if offset < len(text) {
		out = append(out, promptSection{Category: service.ContextCategorySystemPrompt, Text: text[offset:]})
	}
	return out
}

// messageSource 记录一条 canonical 消息的归属分类；Sections 非空时按子片段分别计量。
type messageSource struct {
	Category string
	Sections []promptSection
}

func defaultConversationSource() messageSource {
	return messageSource{Category: service.ContextCategoryConversation}
}

func encodeForCounting(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(raw)
}

func extractMessageCountingContent(message map[string]any) (string, []service.ContextMediaPart) {
	if message == nil {
		return "", nil
	}
	var texts []string
	var media []service.ContextMediaPart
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
				kind := stringValue(part["type"])
				switch kind {
				case "text", "input_text", "output_text":
					if text := stringValue(part["text"]); text != "" {
						texts = append(texts, text)
					}
				case "image_url", "image", "input_image":
					media = append(media, imageMediaPart(part))
				case "video_url", "video", "input_video", "audio_url", "audio", "input_audio":
					media = append(media, service.ContextMediaPart{Kind: strings.TrimSuffix(kind, "_url")})
				default:
					if text := stringValue(part["text"]); text != "" {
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
	if reasoning := stringValue(message["reasoningContent"]); reasoning != "" {
		texts = append(texts, reasoning)
	}
	if calls := message["toolCalls"]; calls != nil {
		if encoded := encodeForCounting(calls); encoded != "" {
			texts = append(texts, encoded)
		}
	}
	return strings.Join(texts, "\n"), media
}

func imageMediaPart(part map[string]any) service.ContextMediaPart {
	rawURL := ""
	switch typed := part["image_url"].(type) {
	case string:
		rawURL = typed
	case map[string]any:
		rawURL = stringValue(typed["url"])
	}
	if data, mimeType, ok := decodeImageDataURL(rawURL); ok && strings.HasPrefix(mimeType, "image/") {
		if config, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && config.Width > 0 && config.Height > 0 {
			return service.ContextMediaPart{Kind: "image", Width: config.Width, Height: config.Height, Bytes: int64(len(data)), HasMetadata: true}
		}
	}
	return service.ContextMediaPart{Kind: "image"}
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

// estimateModelInputUsage 按实际发送的最终系统提示、消息、工具定义、工具选择与响应格式做互斥初估。
func estimateModelInputUsage(systemSections []promptSection, messages []map[string]any, sources []messageSource, toolDefs []map[string]any, toolChoice any, responseFormat map[string]any, counter service.TokenCounter) service.ContextUsageEstimate {
	if counter == nil {
		counter = service.HeuristicTokenCounter{}
	}
	sections := make([]service.ContextSection, 0, len(systemSections)+len(messages)+4)
	for _, section := range systemSections {
		if section.Text == "" {
			continue
		}
		sections = append(sections, service.ContextSection{Category: section.Category, Text: section.Text})
	}
	for index, message := range messages {
		source := defaultConversationSource()
		if index < len(sources) {
			source = sources[index]
		}
		if len(source.Sections) > 0 {
			for _, section := range source.Sections {
				if section.Text != "" {
					sections = append(sections, service.ContextSection{Category: section.Category, Text: section.Text})
				}
			}
			continue
		}
		text, media := extractMessageCountingContent(message)
		if text != "" {
			sections = append(sections, service.ContextSection{Category: source.Category, Text: text, Media: media})
		} else if len(media) > 0 {
			sections = append(sections, service.ContextSection{Category: source.Category, Media: media})
		}
	}
	if len(toolDefs) > 0 {
		sections = append(sections, service.ContextSection{Category: service.ContextCategoryTools, Text: encodeForCounting(toolDefs)})
	}
	otherText := ""
	if toolChoice != nil {
		otherText += encodeForCounting(toolChoice)
	}
	if len(responseFormat) > 0 {
		otherText += encodeForCounting(responseFormat)
	}
	if otherText != "" {
		sections = append(sections, service.ContextSection{Category: service.ContextCategoryOther, Text: otherText})
	}
	return service.EstimateContextUsage(sections, counter)
}
