package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/eventstream"
	"mfncanvas/internal/shared/protocol"
)

type streamingToolCall struct {
	id               string
	name             string
	arguments        string
	thoughtSignature string
}

// StreamingAgentParser 把 Chat Completions、Responses、Claude Messages、Gemini SSE 增量
// 拼成正文、思考和工具调用，并通过回调实时输出 text/reasoning 增量。
type StreamingAgentParser struct {
	protocol         string
	frames           eventstream.Decoder
	text             strings.Builder
	reasoning        strings.Builder
	usage            map[string]any
	toolCalls        map[int]*streamingToolCall
	responseItems    []map[string]any
	responseOutputs  map[int]map[string]any
	responseCallIDs  map[string]int
	claudeBlocks     map[int]map[string]any
	claudeToolJSON   map[int]*strings.Builder
	terminal         bool
	incompleteReason string
	err              error
	emitText         func(string)
	emitReasoning    func(string)
}

func NewStreamingAgentParser(protocol string, onText func(string), onReasoning ...func(string)) *StreamingAgentParser {
	parser := &StreamingAgentParser{protocol: protocol, emitText: onText}
	if len(onReasoning) > 0 {
		parser.emitReasoning = onReasoning[0]
	}
	return parser
}

func (p *StreamingAgentParser) Consume(mimeType string, chunk []byte) {
	if p == nil || p.err != nil || !strings.Contains(strings.ToLower(mimeType), "event-stream") || len(chunk) == 0 {
		return
	}
	p.frames.Feed(chunk, p.consumeEvent)
}

func (p *StreamingAgentParser) Flush() {
	p.frames = eventstream.Decoder{}
}

func (p *StreamingAgentParser) consumeEvent(eventName, data string) {
	if p.err != nil {
		return
	}
	raw := strings.TrimSpace(data)
	if raw == "" {
		return
	}
	if raw == "[DONE]" {
		p.terminal = true
		return
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		p.err = fmt.Errorf("文本流式事件解析失败：%w", err)
		return
	}
	if err := validateTextStreamPayload(payload); err != nil {
		p.err = err
		return
	}
	p.captureUsage(payload)
	switch p.protocol {
	case protocol.TextWireResponses:
		p.consumeResponsesEvent(eventName, payload)
	case protocol.TextWireClaude:
		p.consumeClaudeEvent(payload)
	case protocol.TextWireGemini:
		p.consumeGeminiEvent(payload)
	default:
		p.consumeChatCompletionEvent(payload)
	}
}

func (p *StreamingAgentParser) captureUsage(payload map[string]any) {
	merge := func(candidate map[string]any) {
		sanitized := sanitizeUsageMap(candidate)
		if len(sanitized) == 0 {
			return
		}
		if p.usage == nil {
			p.usage = map[string]any{}
		}
		mergeUsageMap(p.usage, sanitized)
	}
	if usage, ok := payload["usage"].(map[string]any); ok {
		merge(usage)
	}
	if usage, ok := payload["usageMetadata"].(map[string]any); ok {
		mapped := map[string]any{}
		if value, ok := streamUsageInt(usage, "promptTokenCount"); ok {
			mapped["prompt_tokens"] = value
		}
		// Gemini Thinking 思考 Token（thoughtsTokenCount）独立于 candidatesTokenCount，按输出计费必须累加计入 completion_tokens。
		candidates, hasCandidates := streamUsageInt(usage, "candidatesTokenCount")
		thoughts, hasThoughts := streamUsageInt(usage, "thoughtsTokenCount")
		if hasCandidates || hasThoughts {
			mapped["completion_tokens"] = candidates + thoughts
		}
		if hasThoughts {
			mapped["thoughts_tokens"] = thoughts
		}
		if value, ok := streamUsageInt(usage, "totalTokenCount"); ok {
			mapped["total_tokens"] = value
		}
		if value, ok := streamUsageInt(usage, "cachedContentTokenCount"); ok {
			// Gemini promptTokenCount 已包含缓存内容，仅保留独立元数据，不参与输入相加。
			mapped["cached_tokens"] = value
		}
		merge(mapped)
	}
	for _, key := range []string{"response", "message"} {
		nested, _ := payload[key].(map[string]any)
		if usage, ok := nested["usage"].(map[string]any); ok {
			merge(usage)
		}
	}
}

// sanitizeUsageMap 只保留非负整数用量字段并递归合并嵌套明细，忽略小数、负数、溢出与非数字值。
func sanitizeUsageMap(source map[string]any) map[string]any {
	if len(source) == 0 {
		return nil
	}
	out := map[string]any{}
	for key, value := range source {
		switch typed := value.(type) {
		case map[string]any:
			if nested := sanitizeUsageMap(typed); len(nested) > 0 {
				out[key] = nested
			}
		case float64:
			if math.IsNaN(typed) || math.IsInf(typed, 0) || typed < 0 || typed > float64(1<<53) || math.Trunc(typed) != typed {
				continue
			}
			out[key] = typed
		case int:
			if typed >= 0 {
				out[key] = typed
			}
		case int64:
			if typed >= 0 {
				out[key] = typed
			}
		case json.Number:
			if parsed, err := typed.Int64(); err == nil && parsed >= 0 {
				out[key] = float64(parsed)
			}
		}
	}
	return out
}

// mergeUsageMap 按字段存在性合并累计值：已出现的输入/缓存字段不会被后续仅含输出的部分帧覆盖，也绝不相加。
func mergeUsageMap(dst, src map[string]any) {
	for key, value := range src {
		if incoming, ok := value.(map[string]any); ok {
			existing, _ := dst[key].(map[string]any)
			if existing == nil {
				existing = map[string]any{}
			}
			mergeUsageMap(existing, incoming)
			dst[key] = existing
			continue
		}
		dst[key] = value
	}
}

func streamUsageInt(payload map[string]any, key string) (float64, bool) {
	value, exists := payload[key]
	if !exists {
		return 0, false
	}
	switch typed := value.(type) {
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || typed < 0 || typed > float64(1<<53) || math.Trunc(typed) != typed {
			return 0, false
		}
		return typed, true
	case int:
		if typed < 0 {
			return 0, false
		}
		return float64(typed), true
	case int64:
		if typed < 0 {
			return 0, false
		}
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil || parsed < 0 {
			return 0, false
		}
		return float64(parsed), true
	default:
		return 0, false
	}
}

func (p *StreamingAgentParser) appendText(delta string) {
	if delta == "" {
		return
	}
	p.text.WriteString(delta)
	if p.emitText != nil {
		p.emitText(delta)
	}
}

func (p *StreamingAgentParser) appendReasoning(delta string) {
	if delta == "" {
		return
	}
	p.reasoning.WriteString(delta)
	if p.emitReasoning != nil {
		p.emitReasoning(delta)
	}
}

func (p *StreamingAgentParser) markIncomplete(reason string) {
	if p.incompleteReason == "" {
		p.incompleteReason = reason
	}
}

func newOutputIncompleteError(message string) *kernel.AppError {
	appErr := kernel.NewBusinessError(kernel.ReasonOutputIncomplete, message)
	appErr.Retryable = true
	return appErr
}

func (p *StreamingAgentParser) Result() (map[string]any, error) {
	if p == nil {
		return nil, errors.New("流式文本解析器无效")
	}
	if p.err != nil {
		return nil, p.err
	}
	if p.incompleteReason != "" {
		return nil, newOutputIncompleteError("文本模型输出被截断或未完整返回")
	}
	if !p.terminal {
		return nil, newOutputIncompleteError("上游流式响应提前中断：未收到结束标记")
	}
	parsed := map[string]any{"mode": "text", "text": p.text.String()}
	if p.reasoning.Len() > 0 {
		parsed["reasoning"] = p.reasoning.String()
	}
	if len(p.usage) > 0 {
		parsed["usage"] = p.usage
	}
	calls, err := p.toolCallList()
	if err != nil {
		return nil, err
	}
	if len(calls) > 0 {
		parsed["toolCalls"] = calls
	}
	if items := p.responseItemList(); len(items) > 0 {
		parsed["responseItems"] = items
	}
	return parsed, nil
}

// toolCallList 汇总并校验流式原生工具调用：空名称的非空调用必须显式报错，与非流式口径一致，绝不静默丢弃或透传。
func (p *StreamingAgentParser) toolCallList() ([]any, error) {
	if len(p.toolCalls) == 0 {
		return nil, nil
	}
	indices := make([]int, 0, len(p.toolCalls))
	for index, call := range p.toolCalls {
		if call == nil || (strings.TrimSpace(call.name) == "" && strings.TrimSpace(call.id) == "" && call.arguments == "" && call.thoughtSignature == "") {
			continue
		}
		indices = append(indices, index)
	}
	sort.Ints(indices)
	calls := make([]any, 0, len(indices))
	for _, index := range indices {
		call := p.toolCalls[index]
		if strings.TrimSpace(call.name) == "" {
			return nil, newOutputIncompleteError("模型返回了空名称的工具调用")
		}
		mapped := map[string]any{
			"id":        call.id,
			"name":      call.name,
			"arguments": call.arguments,
			"type":      "function",
			"function":  map[string]any{"name": call.name, "arguments": call.arguments},
		}
		if issue := protocol.ToolArgumentsIssue(call.arguments); issue != "" {
			mapped["argumentsError"] = issue
		}
		if call.thoughtSignature != "" {
			mapped["thoughtSignature"] = call.thoughtSignature
		}
		calls = append(calls, mapped)
	}
	return calls, nil
}

func syntheticStreamingToolCallID(name, argsJSON, signature string, index int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d", name, argsJSON, signature, index)))
	return "call_" + hex.EncodeToString(sum[:8])
}

func validateTextStreamPayload(payload map[string]any) error {
	if code, ok := payload["code"].(float64); ok && code != 0 && !math.IsNaN(code) {
		message := strings.TrimSpace(streamStringField(payload, "msg"))
		if message == "" {
			message = "请求失败"
		}
		return errors.New(message)
	}
	errValue, ok := payload["error"].(map[string]any)
	if !ok {
		return nil
	}
	message := strings.TrimSpace(streamStringField(errValue, "message"))
	if message == "" {
		return nil
	}
	return errors.New(message)
}

func streamContentText(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	parts, ok := value.([]any)
	if !ok {
		return ""
	}
	var result strings.Builder
	for _, part := range parts {
		record, _ := part.(map[string]any)
		result.WriteString(streamStringField(record, "text"))
	}
	return result.String()
}

// streamStringField 保留首尾空白。流式 token 的空格经常在片段开头。
func streamStringField(payload map[string]any, key string) string {
	if payload == nil {
		return ""
	}
	text, _ := payload[key].(string)
	return text
}

func streamIntField(payload map[string]any, key string, fallback int) int {
	if payload == nil {
		return fallback
	}
	switch value := payload[key].(type) {
	case float64:
		return int(value)
	case int:
		return value
	case int64:
		return int(value)
	case json.Number:
		parsed, err := value.Int64()
		if err == nil {
			return int(parsed)
		}
	}
	return fallback
}

func firstRawStreamString(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func firstStreamName(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
