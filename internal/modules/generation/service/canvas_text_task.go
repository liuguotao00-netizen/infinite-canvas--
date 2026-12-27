package service

import (
	logsservice "mfncanvas/internal/modules/logs/service"
	"mfncanvas/internal/platform/kernel"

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
	supports := true
	if cfg := input.Config.CapabilityConfig; cfg != nil && cfg.Text != nil && cfg.Text.Streaming != nil {
		supports = *cfg.Text.Streaming
	}
	if !supports {
		return noop
	}
	input.StreamText = true
	input.OnTextDelta = func(delta string) { stream.Publish("text", delta) }
	input.OnReasoningDelta = func(delta string) { stream.Publish("reasoning", delta) }
	return stream.Close
}

func CanvasTextNeedsAgent(input channelsservice.Input) bool {
	return len(input.Tools) > 0 || len(input.ResponseFormat) > 0
}

func FinishParsedCanvasTextAgent(ctx context.Context, adapter protocol.AgentAdapter, raw []byte) (map[string]interface{}, []byte, error) {
	parsed, err := adapter.ParseAgent(ctx, raw)
	if err != nil {
		return nil, raw, CanvasTextClientError(err)
	}
	calls, callErr := ToolCallResultMap(parsed.ToolCalls)
	if callErr != nil {
		return nil, raw, CanvasTextClientError(callErr)
	}
	if strings.TrimSpace(parsed.Text) == "" && len(calls) == 0 {
		return nil, raw, kernel.BadRequest("文本模型没有返回内容")
	}
	out := map[string]interface{}{"mode": "text", "text": parsed.Text, "toolCalls": calls}
	if strings.TrimSpace(parsed.Reasoning) != "" {
		out["reasoning"] = parsed.Reasoning
	}
	wire := AgentWireForAdapter(adapter)
	if items := ExtractAgentResponseItems(wire, raw); len(items) > 0 {
		out["responseItems"] = items
	}
	if usage := TextProviderUsageFromRaw(wire, raw); usage != nil {
		out["usage"] = usage
	}
	return CanvasTextDeliver(out, raw)
}

func RequireCanvasTextResult(out map[string]interface{}) error {
	if out == nil {
		return kernel.BadRequest("文本模型没有返回内容")
	}
	text, _ := out["text"].(string)
	if strings.TrimSpace(text) != "" {
		return nil
	}
	if calls, ok := out["toolCalls"].([]any); ok && len(calls) > 0 {
		return nil
	}
	return kernel.BadRequest("文本模型没有返回内容")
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
	if items, ok := out["responseItems"]; ok && items != nil {
		result["responseItems"] = items
	}
	if usage, ok := out["usage"]; ok && usage != nil {
		result["usage"] = usage
	}
	if execution, ok := out["execution"]; ok && execution != nil {
		result["execution"] = execution
	}
	return result
}

// CanvasTextClientError 将文本执行阶段的非结构化错误转为 400 AppError，
// 同时保留原始 Cause 以便上层通过 errors.As 识别 ProtocolHTTPStatusError（用于熔断、切线与计费对账）。
func CanvasTextClientError(err error) error {
	if err == nil {
		return nil
	}
	var appErr *kernel.AppError
	if errors.As(err, &appErr) {
		return err
	}
	wrapped := kernel.BadRequest(err.Error())
	wrapped.Cause = err
	return wrapped
}
