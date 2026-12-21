package service

import (
	settingssvc "mfncanvas/internal/modules/settings/service"

	logsservice "mfncanvas/internal/modules/logs/service"

	"context"
	"encoding/json"
	"errors"

	channelsservice "mfncanvas/internal/modules/channels/service"

	"mfncanvas/internal/shared/protocol"
	"strings"
)

func BindCanvasTextStream(input *channelsservice.Input, stream *TaskTextStreamPublisher) func() {
	noop := func() {}
	if input == nil || stream == nil {
		return noop
	}
	requested := input.TextOptions.Stream == nil || *input.TextOptions.Stream
	supports := true
	if cfg := input.Config.CapabilityConfig; cfg != nil && cfg.Text != nil && cfg.Text.Streaming != nil {
		supports = *cfg.Text.Streaming
	}
	if !requested || !supports {
		return noop
	}
	input.StreamText = true
	input.OnTextDelta = stream.Publish
	return stream.Close
}

func CanvasTextNeedsAgent(input channelsservice.Input) bool {
	requests := input.AgentRequests
	if requests == nil {
		return false
	}
	if requests.Canonical != nil && len(requests.Canonical.Tools) > 0 {
		return true
	}
	return wireNeedsAgent(requests.ChatCompletion) || wireNeedsAgent(requests.Responses) || wireNeedsAgent(requests.Claude) || wireNeedsAgent(requests.Gemini)
}

func wireNeedsAgent(body map[string]interface{}) bool {
	if len(body) == 0 {
		return false
	}
	if tools, ok := body["tools"].([]any); ok && len(tools) > 0 {
		return true
	}
	if _, ok := body["response_format"]; ok {
		return true
	}
	if text, ok := body["text"].(map[string]any); ok {
		if _, ok := text["format"]; ok {
			return true
		}
	}
	if config, ok := body["generationConfig"].(map[string]any); ok {
		if _, ok := config["responseFormat"]; ok {
			return true
		}
	}
	if tools, ok := body["tools"].([]map[string]any); ok && len(tools) > 0 {
		return true
	}
	return false
}

func FinishParsedCanvasTextAgent(ctx context.Context, adapter protocol.AgentAdapter, raw []byte) (map[string]interface{}, []byte, error) {
	parsed, err := adapter.ParseAgent(ctx, raw)
	if err != nil {
		return nil, raw, CanvasTextClientError(err)
	}
	calls := make([]any, 0, len(parsed.ToolCalls))
	for _, call := range parsed.ToolCalls {
		if strings.TrimSpace(call.Name) == "" {
			continue
		}
		mapped := map[string]any{
			"id":        call.ID,
			"name":      call.Name,
			"arguments": call.Arguments,
			"type":      "function",
			"function":  map[string]any{"name": call.Name, "arguments": call.Arguments},
		}
		if call.ThoughtSignature != "" {
			mapped["thoughtSignature"] = call.ThoughtSignature
		}
		calls = append(calls, mapped)
	}
	if strings.TrimSpace(parsed.Text) == "" && len(calls) == 0 {
		return nil, raw, settingssvc.BadRequest("文本模型没有返回内容")
	}
	out := map[string]interface{}{"mode": "text", "text": parsed.Text, "toolCalls": calls}
	if strings.TrimSpace(parsed.Reasoning) != "" {
		out["reasoning"] = parsed.Reasoning
	}
	return CanvasTextDeliver(out, raw)
}

func FillAgentWire(adapter protocol.AgentAdapter, requests *channelsservice.AgentToolRequests) {
	if adapter == nil || requests == nil {
		return
	}
	switch adapter.Metadata().AgentWire {
	case protocol.TextWireResponses:
		if len(requests.Responses) == 0 && len(requests.ChatCompletion) > 0 {
			requests.Responses = responsesBodyFromChat(requests.ChatCompletion)
		}
	case protocol.TextWireClaude:
		if len(requests.Claude) == 0 && len(requests.ChatCompletion) > 0 {
			requests.Claude = claudeBodyFromChat(requests.ChatCompletion)
		}
	default:
		if len(requests.ChatCompletion) == 0 && requests.Canonical != nil {
			requests.ChatCompletion = chatBodyFromCanonical(requests.Canonical)
		}
	}
}

func chatBodyFromCanonical(source *channelsservice.CanonicalAgentRequest) map[string]interface{} {
	body := map[string]interface{}{}
	if len(source.Messages) > 0 {
		body["messages"] = source.Messages
	}
	if len(source.Tools) > 0 {
		body["tools"] = source.Tools
	}
	if source.ToolChoice != nil {
		body["tool_choice"] = source.ToolChoice
	}
	return body
}

func responsesBodyFromChat(chat map[string]interface{}) map[string]interface{} {
	body := map[string]interface{}{"store": false}
	input := make([]any, 0)
	if messages, ok := chat["messages"].([]any); ok {
		for _, item := range messages {
			message, ok := item.(map[string]any)
			if !ok {
				continue
			}
			role, _ := message["role"].(string)
			if strings.EqualFold(role, "system") {
				if text := textContentString(message["content"]); text != "" {
					body["instructions"] = text
				}
				continue
			}
			input = append(input, map[string]any{"role": role, "content": message["content"]})
		}
	}
	if len(input) > 0 {
		body["input"] = input
	}
	if tools, ok := chat["tools"]; ok {
		body["tools"] = tools
	}
	if choice, ok := chat["tool_choice"]; ok {
		body["tool_choice"] = choice
	}
	if format, ok := chat["response_format"]; ok {
		body["text"] = map[string]any{"format": format}
	}
	return body
}

func claudeBodyFromChat(chat map[string]interface{}) map[string]interface{} {
	body := map[string]interface{}{"max_tokens": 4096}
	messages := make([]any, 0)
	if raw, ok := chat["messages"].([]any); ok {
		for _, item := range raw {
			message, ok := item.(map[string]any)
			if !ok {
				continue
			}
			role, _ := message["role"].(string)
			if strings.EqualFold(role, "system") {
				if text := textContentString(message["content"]); text != "" {
					body["system"] = text
				}
				continue
			}
			messages = append(messages, message)
		}
	}
	body["messages"] = messages
	if tools, ok := chat["tools"]; ok {
		body["tools"] = tools
	}
	return body
}

func textContentString(content any) string {
	switch typed := content.(type) {
	case string:
		return strings.TrimSpace(typed)
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			part, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if text, _ := part["text"].(string); strings.TrimSpace(text) != "" {
				parts = append(parts, strings.TrimSpace(text))
			}
		}
		return strings.TrimSpace(strings.Join(parts, "\n"))
	default:
		return ""
	}
}

func RequireCanvasTextResult(out map[string]interface{}) error {
	if out == nil {
		return settingssvc.BadRequest("文本模型没有返回内容")
	}
	text, _ := out["text"].(string)
	if strings.TrimSpace(text) != "" {
		return nil
	}
	if calls, ok := out["toolCalls"].([]any); ok && len(calls) > 0 {
		return nil
	}
	return settingssvc.BadRequest("文本模型没有返回内容")
}

func TextUsageBody(out map[string]interface{}) []byte {
	if out == nil {
		return nil
	}
	usage, ok := out["usage"]
	if !ok || usage == nil {
		return nil
	}
	raw, err := json.Marshal(map[string]any{"usage": usage})
	if err != nil {
		return nil
	}
	return raw
}

// enrichCanvasTextUsage 影策硬切：流式用量只在 SSE data 帧里，绝不能把整段响应当 JSON。
func enrichCanvasTextUsage(out map[string]interface{}, upstream []byte) {
	if out == nil {
		return
	}
	if usage, ok := out["usage"]; ok && usage != nil {
		return
	}
	if extracted := logsservice.UsageMapFromPayloads(logsservice.ProviderResponsePayloads(upstream)); extracted != nil {
		out["usage"] = extracted
	}
}

// canvasTextDeliver 影策硬切交付：结构化 out + 仅含 usage 的计费体；上游 SSE/原文不再回传。
func CanvasTextDeliver(out map[string]interface{}, upstream []byte) (map[string]interface{}, []byte, error) {
	enrichCanvasTextUsage(out, upstream)
	return out, TextUsageBody(out), nil
}

// canvasTextResultPayload 任务 result_json 只写结构化字段（与影策 delivered 同形）。
func CanvasTextResultPayload(out map[string]interface{}) map[string]any {
	result := map[string]any{}
	if out == nil {
		return result
	}
	if text, ok := out["text"].(string); ok {
		result["text"] = text
	}
	if reasoning, ok := out["reasoning"].(string); ok && strings.TrimSpace(reasoning) != "" {
		result["reasoning"] = reasoning
	}
	if calls, ok := out["toolCalls"]; ok && calls != nil {
		result["toolCalls"] = calls
	}
	if usage, ok := out["usage"]; ok && usage != nil {
		result["usage"] = usage
	}
	return result
}

func CanvasTextClientError(err error) error {
	if err == nil {
		return nil
	}
	var appErr *settingssvc.AppError
	if errors.As(err, &appErr) {
		return err
	}
	return settingssvc.BadRequest(err.Error())
}
