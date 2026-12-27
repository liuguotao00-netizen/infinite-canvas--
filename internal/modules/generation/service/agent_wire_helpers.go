package service

import (
	"encoding/base64"
	"encoding/json"
	"strings"

	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
)

func chatContent(content any) any {
	if text, ok := content.(string); ok {
		return text
	}
	parts, ok := contentParts(content)
	if !ok {
		return ""
	}
	result := make([]any, 0, len(parts))
	for _, part := range parts {
		kind := strings.TrimSpace(stringField(part, "type"))
		switch kind {
		case "text":
			result = append(result, map[string]any{"type": "text", "text": stringField(part, "text")})
		case "image_url", "video_url", "audio_url":
			url := mediaPartURL(part, strings.TrimSuffix(kind, "_url"))
			if url != "" {
				result = append(result, map[string]any{"type": kind, kind: map[string]any{"url": url}})
			}
		}
	}
	return result
}

func textOnlyContent(content any) string {
	if text, ok := content.(string); ok {
		return strings.TrimSpace(text)
	}
	parts, ok := contentParts(content)
	if !ok {
		return ""
	}
	texts := make([]string, 0, len(parts))
	for _, part := range parts {
		if stringField(part, "type") == "text" {
			if text := strings.TrimSpace(stringField(part, "text")); text != "" {
				texts = append(texts, text)
			}
		}
	}
	return strings.TrimSpace(strings.Join(texts, "\n"))
}

func responsesContent(content any) any {
	if text, ok := content.(string); ok {
		return text
	}
	parts, ok := contentParts(content)
	if !ok {
		return ""
	}
	result := make([]any, 0, len(parts))
	for _, part := range parts {
		switch stringField(part, "type") {
		case "text":
			result = append(result, map[string]any{"type": "input_text", "text": stringField(part, "text")})
		case "image_url":
			if url := mediaPartURL(part, "image"); url != "" {
				result = append(result, map[string]any{"type": "input_image", "image_url": url})
			}
		case "video_url":
			if url := mediaPartURL(part, "video"); url != "" {
				result = append(result, map[string]any{"type": "input_text", "text": "[视频] " + url})
			}
		case "audio_url":
			if url := mediaPartURL(part, "audio"); url != "" {
				result = append(result, map[string]any{"type": "input_text", "text": "[音频] " + url})
			}
		}
	}
	return result
}

func claudeContent(content any) any {
	if text, ok := content.(string); ok {
		return text
	}
	parts, ok := contentParts(content)
	if !ok {
		return ""
	}
	result := make([]any, 0, len(parts))
	for _, part := range parts {
		switch stringField(part, "type") {
		case "text":
			result = append(result, map[string]any{"type": "text", "text": stringField(part, "text")})
		case "image_url":
			if url := mediaPartURL(part, "image"); url != "" {
				source := claudeMediaSource(url)
				if source != nil {
					result = append(result, map[string]any{"type": "image", "source": source})
				}
			}
		case "video_url":
			if url := mediaPartURL(part, "video"); url != "" {
				result = append(result, map[string]any{"type": "text", "text": "[视频] " + url})
			}
		case "audio_url":
			if url := mediaPartURL(part, "audio"); url != "" {
				result = append(result, map[string]any{"type": "text", "text": "[音频] " + url})
			}
		}
	}
	return result
}

func claudeMediaSource(url string) map[string]any {
	url = strings.TrimSpace(url)
	if url == "" {
		return nil
	}
	if mimeType, data, ok := splitDataURL(url); ok {
		return map[string]any{"type": "base64", "media_type": mimeType, "data": data}
	}
	return map[string]any{"type": "url", "url": url}
}

func agentGeminiContentParts(content any) ([]any, error) {
	if text, ok := content.(string); ok {
		if strings.TrimSpace(text) == "" {
			return nil, nil
		}
		return []any{map[string]any{"text": text}}, nil
	}
	parts, ok := contentParts(content)
	if !ok {
		return nil, nil
	}
	result := make([]any, 0, len(parts))
	for _, part := range parts {
		switch stringField(part, "type") {
		case "text":
			result = append(result, map[string]any{"text": stringField(part, "text")})
		case "image_url", "video_url", "audio_url":
			kind := strings.TrimSuffix(stringField(part, "type"), "_url")
			if url := mediaPartURL(part, kind); url != "" {
				result = append(result, geminiMediaPart(url, kind))
			}
		}
	}
	return result, nil
}

func geminiMediaPart(url, kind string) map[string]any {
	url = strings.TrimSpace(url)
	if mimeType, data, ok := splitDataURL(url); ok {
		return map[string]any{"inlineData": map[string]any{"mimeType": mimeType, "data": data}}
	}
	mimeType := map[string]string{"image": "image/jpeg", "video": "video/mp4", "audio": "audio/mpeg"}[kind]
	return map[string]any{"fileData": map[string]any{"mimeType": mimeType, "fileUri": url}}
}

func contentParts(content any) ([]map[string]any, bool) {
	switch typed := content.(type) {
	case []any:
		parts := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if part, ok := item.(map[string]any); ok {
				parts = append(parts, part)
			}
		}
		return parts, true
	case []map[string]any:
		return typed, true
	default:
		return nil, false
	}
}

func mediaPartURL(part map[string]any, kind string) string {
	key := kind + "_url"
	raw := part[key]
	if text, ok := raw.(string); ok {
		return strings.TrimSpace(text)
	}
	if object, ok := raw.(map[string]any); ok {
		return strings.TrimSpace(stringField(object, "url"))
	}
	return ""
}

func splitDataURL(value string) (string, string, bool) {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "data:") {
		return "", "", false
	}
	comma := strings.Index(value, ",")
	if comma < 0 {
		return "", "", false
	}
	meta := value[5:comma]
	if !strings.HasSuffix(strings.ToLower(meta), ";base64") {
		return "", "", false
	}
	mimeType := strings.TrimSuffix(meta, ";base64")
	if mimeType == "" {
		return "", "", false
	}
	data := value[comma+1:]
	if _, err := base64.StdEncoding.DecodeString(data); err != nil {
		return "", "", false
	}
	return strings.ToLower(strings.TrimSpace(mimeType)), data, true
}

func stringifyToolArguments(value any) string {
	if text, ok := value.(string); ok {
		if strings.TrimSpace(text) == "" {
			return "{}"
		}
		return text
	}
	if value == nil {
		return "{}"
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func parseToolArgumentsObject(value any) map[string]any {
	if object, ok := value.(map[string]any); ok {
		return object
	}
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		var object map[string]any
		if err := json.Unmarshal([]byte(text), &object); err == nil && object != nil {
			return object
		}
	}
	return map[string]any{}
}

func parseGeminiToolResponse(value string) map[string]any {
	var parsed any
	if err := json.Unmarshal([]byte(value), &parsed); err == nil {
		if object, ok := parsed.(map[string]any); ok && object != nil {
			return object
		}
		return map[string]any{"result": parsed}
	}
	return map[string]any{"result": value}
}

func defaultAgentToolChoice(value any) any {
	if value == nil {
		return "auto"
	}
	return value
}

func toolFunctionMap(tool map[string]any) map[string]any {
	if fn, ok := tool["function"].(map[string]any); ok {
		return fn
	}
	return tool
}

func responsesToolDefinition(tool map[string]any) map[string]any {
	fn := toolFunctionMap(tool)
	result := map[string]any{"type": "function", "name": stringField(fn, "name")}
	if description := stringField(fn, "description"); description != "" {
		result["description"] = description
	}
	if params, ok := fn["parameters"]; ok && params != nil {
		result["parameters"] = params
	}
	return result
}

func claudeToolDefinition(tool map[string]any) map[string]any {
	fn := toolFunctionMap(tool)
	result := map[string]any{"name": stringField(fn, "name")}
	if description := stringField(fn, "description"); description != "" {
		result["description"] = description
	}
	if schema, ok := fn["parameters"]; ok && schema != nil {
		result["input_schema"] = schema
	} else if schema, ok := fn["input_schema"]; ok && schema != nil {
		result["input_schema"] = schema
	} else {
		result["input_schema"] = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	return result
}

func claudeToolChoice(value any) any {
	if value == nil {
		return nil
	}
	switch typed := value.(type) {
	case string:
		switch strings.TrimSpace(typed) {
		case "", "auto":
			return map[string]any{"type": "auto"}
		case "required", "any":
			return map[string]any{"type": "any"}
		case "none":
			return nil
		}
	case map[string]any:
		return typed
	}
	return value
}

func geminiToolDeclaration(tool map[string]any) map[string]any {
	fn := toolFunctionMap(tool)
	result := map[string]any{"name": stringField(fn, "name")}
	if description := stringField(fn, "description"); description != "" {
		result["description"] = description
	}
	if params, ok := fn["parameters"]; ok && params != nil {
		result["parameters"] = params
	} else if params, ok := fn["input_schema"]; ok && params != nil {
		result["parameters"] = params
	}
	return result
}

// IsPromptCacheKeyRejected 判断上游是否明确拒绝 prompt_cache_key，用于去除字段重试一次。
func IsPromptCacheKeyRejected(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	if !strings.Contains(text, "prompt_cache_key") {
		return false
	}
	return strings.Contains(text, "400") || strings.Contains(text, "422") || strings.Contains(text, "bad request") || strings.Contains(text, "unprocessable") || strings.Contains(text, "unknown") || strings.Contains(text, "unsupported")
}

func stringField(object map[string]any, key string) string {
	if object == nil {
		return ""
	}
	text, _ := object[key].(string)
	return text
}

// ToolCallResultMap 将协议工具调用映射为标准输出数组；遇到空名称工具调用显式报错，绝不静默吞丢。
func ToolCallResultMap(calls []protocol.AgentToolCall) ([]any, error) {
	result := make([]any, 0, len(calls))
	for _, call := range calls {
		if strings.TrimSpace(call.Name) == "" {
			appErr := kernel.NewBusinessError(kernel.ReasonOutputIncomplete, "模型返回了空名称的工具调用")
			appErr.Retryable = true
			return nil, appErr
		}
		mapped := map[string]any{
			"id":        call.ID,
			"name":      call.Name,
			"arguments": call.Arguments,
			"type":      "function",
			"function":  map[string]any{"name": call.Name, "arguments": call.Arguments},
		}
		if call.ArgumentsError != "" {
			mapped["argumentsError"] = call.ArgumentsError
		}
		if call.ThoughtSignature != "" {
			mapped["thoughtSignature"] = call.ThoughtSignature
		}
		result = append(result, mapped)
	}
	return result, nil
}

func ExtractAgentResponseItems(wire string, raw []byte) []map[string]any {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil {
		return nil
	}
	return extractAgentResponseItemsFromPayload(wire, payload)
}

func extractAgentResponseItemsFromPayload(wire string, payload map[string]any) []map[string]any {
	if payload == nil {
		return nil
	}
	var rawItems []any
	switch wire {
	case protocol.TextWireResponses:
		rawItems, _ = payload["output"].([]any)
	case protocol.TextWireClaude:
		rawItems, _ = payload["content"].([]any)
	case protocol.TextWireGemini:
		if candidates, ok := payload["candidates"].([]any); ok && len(candidates) > 0 {
			if candidate, ok := candidates[0].(map[string]any); ok {
				if content, ok := candidate["content"].(map[string]any); ok {
					rawItems, _ = content["parts"].([]any)
				}
			}
		}
	}
	items := make([]map[string]any, 0, len(rawItems))
	for _, raw := range rawItems {
		if item, ok := raw.(map[string]any); ok && item != nil {
			items = append(items, item)
		}
	}
	return items
}
