package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
)

// CanvasTextStream 让 ExecuteCanvasText 在上游 SSE 过程中回调正文增量。
// UserID 与 TaskID 都非空时，增量还会经 publisher 批量写入 task_text_deltas，并推到 SubscribeTaskTextDeltas。
type CanvasTextStream struct {
	OnTextDelta func(string)
	UserID      string
	TaskID      string
}

// ExecuteCanvasText 同步跑完文本。有工具或结构化输出时走声明式 Agent；其余优先 RunDeclarativeGeneration。
// stream 非空且模型允许流式时，已知文本线会在生成过程中调用 OnTextDelta。
func ExecuteCanvasText(ctx context.Context, channel model.ModelChannel, row model.ChannelModel, profile *generation.ModelCapabilityConfig, body []byte, contentType string, stream *CanvasTextStream) (map[string]interface{}, []byte, error) {
	input, err := canvasTextGenerationInput(channel, row, profile, body, contentType)
	if err != nil {
		return nil, nil, err
	}
	ctx, err = ContextWithProtocolRegistry(ctx)
	if err != nil {
		return nil, nil, err
	}
	closeStream := bindCanvasTextStream(&input, stream)
	defer closeStream()
	protocolID := adminFirstNonEmpty(input.Config.InterfaceType, row.Protocol)
	if canvasTextNeedsAgent(input) {
		agent, ok := generation.AgentProtocolAdapterForContext(ctx, protocolID)
		if !ok {
			return nil, nil, BadAuthRequest("当前文本协议不支持工具调用")
		}
		return runCanvasTextAgent(ctx, input, agent)
	}
	if strings.TrimSpace(channel.ID) != "custom" {
		if input.StreamText {
			out, runErr := runPreparedDeclarativeText(ctx, input)
			if runErr != nil {
				return nil, nil, canvasTextClientError(runErr)
			}
			if err := requireCanvasTextResult(out); err != nil {
				return nil, nil, err
			}
			return out, textUsageBody(out), nil
		}
		out, handled, runErr := RunDeclarativeGeneration(ctx, "text", channel, row.ModelKey, body, contentType)
		if runErr != nil {
			return nil, nil, canvasTextClientError(runErr)
		}
		if !handled {
			return nil, nil, BadAuthRequest("文本协议不可执行")
		}
		if err := requireCanvasTextResult(out); err != nil {
			return nil, nil, err
		}
		return out, textUsageBody(out), nil
	}
	adapter, found := generation.DeclarativeProtocolAdapterForContext(ctx, protocolID)
	if !found || adapter == nil {
		return nil, nil, BadAuthRequest("文本协议不可执行")
	}
	out, runErr := RunDeclarativeProtocolTask(ctx, input, adapter)
	if runErr != nil {
		return nil, nil, canvasTextClientError(runErr)
	}
	if err := requireCanvasTextResult(out); err != nil {
		return nil, nil, err
	}
	return out, textUsageBody(out), nil
}

func bindCanvasTextStream(input *generation.Input, stream *CanvasTextStream) func() {
	noop := func() {}
	if input == nil || stream == nil {
		return noop
	}
	if stream.OnTextDelta == nil && (strings.TrimSpace(stream.UserID) == "" || strings.TrimSpace(stream.TaskID) == "") {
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
	caller := stream.OnTextDelta
	var publisher *taskTextStreamPublisher
	if userID, taskID := strings.TrimSpace(stream.UserID), strings.TrimSpace(stream.TaskID); userID != "" && taskID != "" {
		publisher = newTaskTextStreamPublisher(userID, taskID)
	}
	input.OnTextDelta = func(delta string) {
		if caller != nil {
			caller(delta)
		}
		if publisher != nil {
			publisher.Publish(delta)
		}
	}
	return func() {
		if publisher != nil {
			publisher.Close()
		}
	}
}

func runPreparedDeclarativeText(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
	protocolID := strings.TrimSpace(input.Config.InterfaceType)
	adapter, found := generation.DeclarativeProtocolAdapterForContext(ctx, protocolID)
	if !found || adapter == nil {
		return nil, BadAuthRequest("文本协议不可执行")
	}
	if protocolDetachedPolling(adapter, "text") {
		return SubmitDeclarativeProtocolTask(ctx, input, adapter)
	}
	return RunDeclarativeProtocolTask(ctx, input, adapter)
}

func canvasTextGenerationInput(channel model.ModelChannel, row model.ChannelModel, profile *generation.ModelCapabilityConfig, body []byte, contentType string) (generation.Input, error) {
	protocolID := strings.TrimSpace(row.Protocol)
	input, err := generationInputFromChannelRequest("text", channel, row.ModelKey, protocolID, body, contentType)
	if err == nil || strings.TrimSpace(channel.ID) != "custom" {
		return input, err
	}
	cfg := generation.Config{
		ChannelID:        channel.ID,
		ChannelModelKey:  row.ModelKey,
		InterfaceType:    protocolID,
		APIFormat:        normalizeChannelAPIFormat(channel.APIFormat),
		BaseURL:          strings.TrimSpace(channel.BaseURL),
		APIKey:           strings.TrimSpace(channel.APIKey),
		Model:            adminFirstNonEmpty(row.ProviderModelKey, row.ModelKey),
		ProviderModelKey: adminFirstNonEmpty(row.ProviderModelKey, row.ModelKey),
	}
	input = generation.Input{Mode: "text", Config: cfg}
	var payload map[string]interface{}
	if len(body) > 0 {
		if unmarshalErr := json.Unmarshal(body, &payload); unmarshalErr != nil {
			return generation.Input{}, BadAuthRequest("任务参数无效")
		}
	}
	applyGenerationPayload(&input, payload)
	generation.AttachCapabilityToInput(&input, profile)
	if finishErr := generation.FinishMediaRequest(&input); finishErr != nil {
		return generation.Input{}, BadAuthRequest(finishErr.Error())
	}
	return input, nil
}

func canvasTextNeedsAgent(input generation.Input) bool {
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

func runCanvasTextAgent(ctx context.Context, input generation.Input, adapter protocol.AgentAdapter) (map[string]interface{}, []byte, error) {
	fillAgentWire(adapter, input.AgentRequests)
	request := map[string]any{
		"chatCompletion": input.AgentRequests.ChatCompletion,
		"responses":      input.AgentRequests.Responses,
		"claude":         input.AgentRequests.Claude,
		"gemini":         input.AgentRequests.Gemini,
	}
	spec, err := adapter.BuildAgent(ctx, protocol.AgentRequestContext{
		BaseURL: input.Config.BaseURL,
		Model:   input.Config.Model,
		Request: request,
	})
	if err != nil {
		return nil, nil, canvasTextClientError(err)
	}
	applyDeclarativeTextThinking(input, &spec)
	if input.StreamText {
		if wire := agentTextStreamWire(adapter, spec); wire != "" {
			return runCanvasTextAgentStream(ctx, input, adapter, spec, wire)
		}
	}
	raw, err := executeProtocolRequest(ctx, protocolTransportFromInput(input), spec)
	if err != nil {
		return nil, nil, canvasTextClientError(err)
	}
	parsed, err := adapter.ParseAgent(ctx, raw)
	if err != nil {
		return nil, raw, canvasTextClientError(err)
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
		return nil, raw, BadAuthRequest("文本模型没有返回内容")
	}
	out := map[string]interface{}{"mode": "text", "text": parsed.Text, "toolCalls": calls}
	if strings.TrimSpace(parsed.Reasoning) != "" {
		out["reasoning"] = parsed.Reasoning
	}
	return canvasTextDeliver(out, raw)
}

func runCanvasTextAgentStream(ctx context.Context, input generation.Input, adapter protocol.AgentAdapter, spec protocol.RequestSpec, wire string) (map[string]interface{}, []byte, error) {
	body := protocolBodyObject(spec.Body)
	if body == nil {
		return nil, nil, BadAuthRequest("声明式文本请求体必须是 JSON 对象")
	}
	body["stream"] = true
	spec.Body = body
	if wire == protocol.TextWireChatCompletion {
		if err := ensureChatCompletionStreamUsage(body); err != nil {
			return nil, nil, canvasTextClientError(err)
		}
	}
	raw, mimeType, parser, err := executeTextWireStream(ctx, protocolTransportFromInput(input), spec, body, wire, func() *streamingAgentParser {
		return newStreamingAgentParser(wire, input.OnTextDelta)
	})
	if err != nil {
		return nil, nil, canvasTextClientError(err)
	}
	if !strings.Contains(strings.ToLower(mimeType), "event-stream") {
		return finishParsedCanvasTextAgent(ctx, adapter, raw)
	}
	parser.flush()
	parsed, err := parser.result()
	if err != nil {
		return nil, raw, canvasTextClientError(err)
	}
	text, _ := parsed["text"].(string)
	reasoning, _ := parsed["reasoning"].(string)
	calls, _ := parsed["toolCalls"].([]any)
	if calls == nil {
		calls = []any{}
	}
	if strings.TrimSpace(text) == "" && len(calls) == 0 {
		return nil, raw, BadAuthRequest("文本模型没有返回内容")
	}
	out := map[string]interface{}{"mode": "text", "text": text, "toolCalls": calls}
	if strings.TrimSpace(reasoning) != "" {
		out["reasoning"] = reasoning
	}
	if usage, ok := parsed["usage"].(map[string]any); ok && len(usage) > 0 {
		out["usage"] = usage
	}
	return canvasTextDeliver(out, raw)
}

func finishParsedCanvasTextAgent(ctx context.Context, adapter protocol.AgentAdapter, raw []byte) (map[string]interface{}, []byte, error) {
	parsed, err := adapter.ParseAgent(ctx, raw)
	if err != nil {
		return nil, raw, canvasTextClientError(err)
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
		return nil, raw, BadAuthRequest("文本模型没有返回内容")
	}
	out := map[string]interface{}{"mode": "text", "text": parsed.Text, "toolCalls": calls}
	if strings.TrimSpace(parsed.Reasoning) != "" {
		out["reasoning"] = parsed.Reasoning
	}
	return canvasTextDeliver(out, raw)
}

func fillAgentWire(adapter protocol.AgentAdapter, requests *generation.AgentToolRequests) {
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

func chatBodyFromCanonical(source *generation.CanonicalAgentRequest) map[string]interface{} {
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

func requireCanvasTextResult(out map[string]interface{}) error {
	if out == nil {
		return BadAuthRequest("文本模型没有返回内容")
	}
	text, _ := out["text"].(string)
	if strings.TrimSpace(text) != "" {
		return nil
	}
	if calls, ok := out["toolCalls"].([]any); ok && len(calls) > 0 {
		return nil
	}
	return BadAuthRequest("文本模型没有返回内容")
}

func textUsageBody(out map[string]interface{}) []byte {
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
	if extracted := usageMapFromPayloads(providerResponsePayloads(upstream)); extracted != nil {
		out["usage"] = extracted
	}
}

// canvasTextDeliver 影策硬切交付：结构化 out + 仅含 usage 的计费体；上游 SSE/原文不再回传。
func canvasTextDeliver(out map[string]interface{}, upstream []byte) (map[string]interface{}, []byte, error) {
	enrichCanvasTextUsage(out, upstream)
	return out, textUsageBody(out), nil
}

// canvasTextResultPayload 任务 result_json 只写结构化字段（与影策 delivered 同形）。
func canvasTextResultPayload(out map[string]interface{}) map[string]any {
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

func canvasTextClientError(err error) error {
	if err == nil {
		return nil
	}
	var appErr *AppError
	if errors.As(err, &appErr) {
		return err
	}
	return BadAuthRequest(err.Error())
}
