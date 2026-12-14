package service

import (
	"encoding/json"
	"strconv"
	"strings"
)

const (
	billingUsageSourceProvider     = "provider"
	billingUsageSourceVideoFormula = "video_formula"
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
	for _, payload := range providerResponsePayloads(body) {
		if capability == "video" {
			if tokens, ok := videoCompletionTokens(payload, false); ok {
				usage.OutputTokens = tokens
				usage.Available = true
			}
			continue
		}
		rawUsage, _ := payload["usage"].(map[string]any)
		if rawUsage == nil {
			continue
		}
		applyTextTokenUsage(&usage, rawUsage)
	}
	return usage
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

func providerResponsePayloads(responseBody []byte) []map[string]any {
	if len(responseBody) == 0 {
		return nil
	}
	trimmed := strings.TrimSpace(string(responseBody))
	if strings.HasPrefix(trimmed, "data:") {
		result := make([]map[string]any, 0)
		for _, line := range strings.Split(trimmed, "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			raw := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if raw == "" || raw == "[DONE]" {
				continue
			}
			var payload map[string]any
			if json.Unmarshal([]byte(raw), &payload) == nil {
				result = append(result, payload)
			}
		}
		return result
	}
	var payload map[string]any
	if json.Unmarshal(responseBody, &payload) != nil {
		return nil
	}
	return []map[string]any{payload}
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

