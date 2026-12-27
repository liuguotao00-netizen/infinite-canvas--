package service

import (
	"encoding/json"
	"math"
	"strings"

	channelsvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/shared/protocol"
)

// TextContextWindow 返回本次请求配置的实际模型窗口；未声明时返回 0（未知）。
func TextContextWindow(input channelsvc.Input) int {
	if input.Config.CapabilityConfig == nil || input.Config.CapabilityConfig.Text == nil {
		return 0
	}
	if input.Config.CapabilityConfig.Text.ContextWindowTokens > 0 {
		return input.Config.CapabilityConfig.Text.ContextWindowTokens
	}
	return 0
}

// EffectiveTextOutputLimit 从最终请求体读取实际发送的显式输出上限，不把模型声明值直接当作已生效限制。
func EffectiveTextOutputLimit(wire string, body map[string]any) int {
	if body == nil {
		return 0
	}
	switch wire {
	case protocol.TextWireClaude:
		if value := bodyIntValue(body["max_tokens"]); value > 0 {
			return value
		}
		return 0
	case protocol.TextWireResponses:
		if value := bodyIntValue(body["max_output_tokens"]); value > 0 {
			return value
		}
		return 0
	case "gemini":
		if config, ok := body["generationConfig"].(map[string]any); ok {
			if value := bodyIntValue(config["maxOutputTokens"]); value > 0 {
				return value
			}
		}
		return 0
	default:
		for _, key := range []string{"max_completion_tokens", "max_tokens"} {
			if value := bodyIntValue(body[key]); value > 0 {
				return value
			}
		}
		return 0
	}
}

func bodyIntValue(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || typed < 0 || math.Trunc(typed) != typed || typed > float64(1<<53) {
			return 0
		}
		return int(typed)
	case json.Number:
		if parsed, err := typed.Int64(); err == nil && parsed >= 0 {
			return int(parsed)
		}
	}
	return 0
}

func usageIntValue(usage map[string]any, key string) (int64, bool, bool) {
	value, exists := usage[key]
	if !exists || value == nil {
		return 0, false, true
	}
	switch typed := value.(type) {
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || typed < 0 || typed > float64(1<<53) || math.Trunc(typed) != typed {
			return 0, true, false
		}
		return int64(typed), true, true
	case int:
		if typed < 0 {
			return 0, true, false
		}
		return int64(typed), true, true
	case int64:
		if typed < 0 {
			return 0, true, false
		}
		return typed, true, true
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil || parsed < 0 {
			return 0, true, false
		}
		return parsed, true, true
	default:
		return 0, true, false
	}
}

// NormalizeTextProviderInputTokens 按协议规则归一化供应商输入总量；缺失或非法返回 false（绝不从输出/总量反推）。
func NormalizeTextProviderInputTokens(wire string, usage map[string]any) (int64, bool) {
	if len(usage) == 0 {
		return 0, false
	}
	switch wire {
	case protocol.TextWireChatCompletion:
		value, present, valid := usageIntValue(usage, "prompt_tokens")
		return value, present && valid
	case protocol.TextWireResponses:
		value, present, valid := usageIntValue(usage, "input_tokens")
		return value, present && valid
	case protocol.TextWireClaude:
		input, present, valid := usageIntValue(usage, "input_tokens")
		if !present || !valid {
			return 0, false
		}
		cacheWrite, writePresent, writeValid := usageIntValue(usage, "cache_creation_input_tokens")
		if writePresent && !writeValid {
			return 0, false
		}
		cacheRead, readPresent, readValid := usageIntValue(usage, "cache_read_input_tokens")
		if readPresent && !readValid {
			return 0, false
		}
		total := input + cacheWrite + cacheRead
		if total < 0 || total > 1<<53 {
			return 0, false
		}
		return total, true
	case "gemini":
		value, present, valid := usageIntValue(usage, "prompt_tokens")
		return value, present && valid
	default:
		prompt, promptPresent, promptValid := usageIntValue(usage, "prompt_tokens")
		input, inputPresent, inputValid := usageIntValue(usage, "input_tokens")
		if promptPresent && !promptValid || inputPresent && !inputValid {
			return 0, false
		}
		if promptPresent && inputPresent && prompt != input {
			return 0, false
		}
		if inputPresent {
			return input, true
		}
		if promptPresent {
			return prompt, true
		}
		return 0, false
	}
}

// BuildTextExecutionFacts 生成仅包含数值与枚举的执行事实，供任务 result_json 保存并由 Agent 读取。
func BuildTextExecutionFacts(wire string, input channelsvc.Input, finalBody map[string]any, usage map[string]any) map[string]any {
	facts := map[string]any{}
	if wire != "" {
		facts["wire"] = wire
	}
	if window := TextContextWindow(input); window > 0 {
		facts["contextWindow"] = window
	}
	if limit := EffectiveTextOutputLimit(wire, finalBody); limit > 0 {
		facts["maxOutputTokens"] = limit
	}
	if tokens, ok := NormalizeTextProviderInputTokens(wire, usage); ok {
		facts["inputTokens"] = tokens
	}
	return facts
}

// TextProviderUsageFromRaw 从非流式整包响应提取协议相关 usage 映射；缺失或负载损坏返回 nil。
func TextProviderUsageFromRaw(wire string, raw []byte) map[string]any {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil || payload == nil {
		return nil
	}
	usage, _ := payload["usage"].(map[string]any)
	if wire == protocol.TextWireResponses {
		if nested, ok := payload["response"].(map[string]any); ok {
			if nestedUsage, ok := nested["usage"].(map[string]any); ok {
				usage = nestedUsage
			}
		}
	}
	if wire == "gemini" {
		if meta, ok := payload["usageMetadata"].(map[string]any); ok {
			mapped := map[string]any{}
			if value, ok := streamUsageInt(meta, "promptTokenCount"); ok {
				mapped["prompt_tokens"] = value
			}
			// Gemini Thinking 思考 Token（thoughtsTokenCount）独立于 candidatesTokenCount，必须累加计入输出 Token。
			candidates, hasCandidates := streamUsageInt(meta, "candidatesTokenCount")
			thoughts, hasThoughts := streamUsageInt(meta, "thoughtsTokenCount")
			if hasCandidates || hasThoughts {
				mapped["completion_tokens"] = candidates + thoughts
			}
			if hasThoughts {
				mapped["thoughts_tokens"] = thoughts
			}
			if value, ok := streamUsageInt(meta, "totalTokenCount"); ok {
				mapped["total_tokens"] = value
			}
			if value, ok := streamUsageInt(meta, "cachedContentTokenCount"); ok {
				mapped["cached_tokens"] = value
			}
			usage = mapped
		}
	}
	if len(usage) == 0 {
		return nil
	}
	sanitized := sanitizeUsageMap(usage)
	if len(sanitized) == 0 {
		return nil
	}
	return sanitized
}
