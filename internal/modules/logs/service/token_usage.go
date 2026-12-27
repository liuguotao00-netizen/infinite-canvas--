package service

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"mfncanvas/internal/shared/eventstream"
)

type TokenUsage struct {
	InputTokens      int64
	OutputTokens     int64
	CachedTokens     int64
	CacheWriteTokens int64
	Available        bool
}

func ParseTokenUsageFromResponse(body []byte, capability string) TokenUsage {
	usage := TokenUsage{}
	for _, payload := range ProviderResponsePayloads(body) {
		if capability == "video" {
			if tokens, ok := videoCompletionTokens(payload, false); ok {
				usage.OutputTokens = tokens
				usage.Available = true
			}
			continue
		}
		if rawUsage, ok := payload["usage"].(map[string]any); ok && rawUsage != nil {
			applyTextTokenUsage(&usage, rawUsage)
		}
		if meta, ok := payload["usageMetadata"].(map[string]any); ok && meta != nil {
			applyGeminiUsageMetadata(&usage, meta)
		}
	}
	return usage
}

// applyGeminiUsageMetadata 解析 Gemini 原生 usageMetadata，并将 thoughtsTokenCount 累加计入输出 Token，避免丢弃思考成本。
func applyGeminiUsageMetadata(dest *TokenUsage, meta map[string]any) {
	if dest == nil || len(meta) == 0 {
		return
	}
	promptTokens, hasPrompt := firstInt64Value(meta, "promptTokenCount")
	candidatesTokens, hasCandidates := firstInt64Value(meta, "candidatesTokenCount")
	thoughtsTokens, hasThoughts := firstInt64Value(meta, "thoughtsTokenCount")
	if hasPrompt && promptTokens >= 0 {
		dest.InputTokens = promptTokens
		dest.Available = true
	}
	if (hasCandidates && candidatesTokens >= 0) || (hasThoughts && thoughtsTokens >= 0) {
		var out int64
		if hasCandidates && candidatesTokens > 0 {
			out += candidatesTokens
		}
		if hasThoughts && thoughtsTokens > 0 {
			out += thoughtsTokens
		}
		dest.OutputTokens = out
		dest.Available = true
	}
	if cached, ok := firstInt64Value(meta, "cachedContentTokenCount"); ok && cached >= 0 {
		dest.CachedTokens = cached
	}
}

func applyTextTokenUsage(dest *TokenUsage, usage map[string]any) {
	inputTokens, inputAvailable := firstInt64Value(usage, "input_tokens", "prompt_tokens")
	outputTokens, outputAvailable := firstInt64Value(usage, "output_tokens", "completion_tokens")
	if outputAvailable {
		dest.OutputTokens = outputTokens
	}
	if inputAvailable || outputAvailable {
		dest.Available = true
	}
	inputDetails, hasInputDetails := usage["input_tokens_details"].(map[string]any)
	promptDetails, hasPromptDetails := usage["prompt_tokens_details"].(map[string]any)
	if hasInputDetails {
		dest.CachedTokens = firstInt64(inputDetails, "cached_tokens", "cache_read_input_tokens")
	}
	if hasPromptDetails && dest.CachedTokens == 0 {
		dest.CachedTokens = firstInt64(promptDetails, "cached_tokens", "cache_read_input_tokens")
	}
	if dest.CachedTokens == 0 {
		dest.CachedTokens = firstInt64(usage, "cached_tokens", "cache_read_input_tokens", "prompt_cache_hit_tokens")
	}
	for _, details := range []map[string]any{inputDetails, promptDetails} {
		if written, ok := firstInt64Value(details, "cache_creation_input_tokens", "cache_write_tokens"); ok {
			dest.CacheWriteTokens = written
		}
	}
	_, hasPromptTokens := usage["prompt_tokens"]
	written, hasWrite := firstInt64Value(usage, "cache_creation_input_tokens")
	read, hasRead := firstInt64Value(usage, "cache_read_input_tokens")
	if inputAvailable && !hasPromptTokens && !hasInputDetails && (hasWrite || hasRead) {
		dest.CachedTokens, dest.CacheWriteTokens = read, written
		inputTokens += read + written
	}
	if inputAvailable {
		dest.InputTokens = inputTokens
	}
}

func videoCompletionTokens(payload map[string]any, arkProtocol bool) (int64, bool) {
	if status, exists := payload["status"]; exists {
		text, ok := status.(string)
		status := strings.ToLower(strings.TrimSpace(text))
		if !ok || (status != "succeeded" && (arkProtocol || (status != "completed" && status != "success"))) {
			return 0, false
		}
	}
	usage, _ := payload["usage"].(map[string]any)
	value, exists := usage["completion_tokens"]
	if !exists && !arkProtocol {
		value, exists = usage["output_tokens"]
	}
	if !exists {
		value = usage["total_tokens"]
	}
	switch typed := value.(type) {
	case json.Number:
		tokens, err := typed.Int64()
		if err != nil || tokens <= 0 {
			return 0, false
		}
		return tokens, true
	case float64:
		tokens := int64(typed)
		if tokens <= 0 {
			return 0, false
		}
		return tokens, true
	default:
		return 0, false
	}
}

// ProviderResponsePayloads 对齐影策：整包 JSON 直接解；流式则按 SSE 帧拆 data，不能把整段当 JSON。
func ProviderResponsePayloads(responseBody []byte) []map[string]any {
	if len(responseBody) == 0 {
		return nil
	}
	if payload, ok := decodeProviderResponsePayload(responseBody); ok {
		return []map[string]any{normalizeProviderUsagePayload(payload)}
	}
	result := make([]map[string]any, 0)
	var decoder eventstream.Decoder
	decoder.Feed(responseBody, func(_, raw string) {
		if event, ok := decodeProviderResponsePayload([]byte(raw)); ok {
			result = append(result, normalizeProviderUsagePayload(event))
		}
	})
	return result
}

func decodeProviderResponsePayload(data []byte) (map[string]any, bool) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var payload map[string]any
	err := decoder.Decode(&payload)
	return payload, err == nil && payload != nil
}

// normalizeProviderUsagePayload 把 Responses API 终态 SSE 里嵌套的 response.usage 提到顶层，便于计费解析。
func normalizeProviderUsagePayload(payload map[string]any) map[string]any {
	if payload == nil {
		return nil
	}
	if response, ok := payload["response"].(map[string]any); ok {
		for key, value := range response {
			if _, exists := payload[key]; !exists {
				payload[key] = value
			}
		}
	}
	return payload
}

func UsageMapFromPayloads(payloads []map[string]any) map[string]any {
	var last map[string]any
	for _, payload := range payloads {
		if usage, ok := payload["usage"].(map[string]any); ok && len(usage) > 0 {
			last = usage
			continue
		}
		if message, ok := payload["message"].(map[string]any); ok {
			if usage, ok := message["usage"].(map[string]any); ok && len(usage) > 0 {
				last = usage
			}
		}
	}
	return last
}

func firstInt64Value(values map[string]any, keys ...string) (int64, bool) {
	for _, key := range keys {
		if value, ok := values[key]; ok {
			if n, ok := jsonNumberInt64(value); ok {
				return n, true
			}
		}
	}
	return 0, false
}

func firstInt64(values map[string]any, keys ...string) int64 {
	n, ok := firstInt64Value(values, keys...)
	if ok {
		return n
	}
	return 0
}

func jsonNumberInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case json.Number:
		n, err := typed.Int64()
		return n, err == nil
	case float64:
		return int64(typed), true
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}
