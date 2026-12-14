package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"mfncanvas/protocol"
)

// textEventDecoder 解码上游 SSE 的 event / data 字段。只有空行才会派发事件。
type textEventDecoder struct {
	line    bytes.Buffer
	afterCR bool
	started bool
	event   string
	data    []string
}

func (d *textEventDecoder) Feed(chunk []byte, emit func(event, data string)) {
	for len(chunk) > 0 {
		if d.afterCR {
			d.afterCR = false
			if chunk[0] == '\n' {
				chunk = chunk[1:]
				continue
			}
		}
		end := bytes.IndexAny(chunk, "\r\n")
		if end < 0 {
			d.line.Write(chunk)
			return
		}
		d.line.Write(chunk[:end])
		d.afterCR = chunk[end] == '\r'
		chunk = chunk[end+1:]
		line := d.line.String()
		d.line.Reset()
		if !d.started {
			line = strings.TrimPrefix(line, "\uFEFF")
			d.started = true
		}
		if line == "" {
			if len(d.data) > 0 {
				emit(d.event, strings.Join(d.data, "\n"))
			}
			d.event, d.data = "", nil
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		switch field {
		case "data":
			d.data = append(d.data, strings.TrimPrefix(value, " "))
		case "event":
			d.event = strings.TrimPrefix(value, " ")
		}
	}
}

type streamingToolCall struct {
	id        string
	name      string
	arguments string
}

// streamingAgentParser 把 Chat Completions、Responses、Claude Messages 的 SSE 增量拼成正文和工具调用。
// 正文增量在每个 data 事件到达时通过 emit 回调，不等待响应结束。
type streamingAgentParser struct {
	protocol  string
	frames    textEventDecoder
	text      strings.Builder
	reasoning strings.Builder
	usage     map[string]any
	toolCalls map[int]*streamingToolCall
	terminal  bool
	err       error
	emit      func(string)
}

func newStreamingAgentParser(protocol string, emit func(string)) *streamingAgentParser {
	return &streamingAgentParser{protocol: protocol, emit: emit}
}

func (p *streamingAgentParser) consume(mimeType string, chunk []byte) {
	if p == nil || p.err != nil || !strings.Contains(strings.ToLower(mimeType), "event-stream") || len(chunk) == 0 {
		return
	}
	p.frames.Feed(chunk, p.consumeEvent)
}

func (p *streamingAgentParser) flush() {
	p.frames = textEventDecoder{}
}

func (p *streamingAgentParser) consumeEvent(eventName, data string) {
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
	default:
		p.consumeChatCompletionEvent(payload)
	}
}

func (p *streamingAgentParser) captureUsage(payload map[string]any) {
	if usage, ok := payload["usage"].(map[string]any); ok && len(usage) > 0 {
		p.usage = usage
	}
	for _, key := range []string{"response", "message"} {
		nested, _ := payload[key].(map[string]any)
		if usage, ok := nested["usage"].(map[string]any); ok && len(usage) > 0 {
			p.usage = usage
		}
	}
}

func (p *streamingAgentParser) consumeResponsesEvent(eventName string, payload map[string]any) {
	eventType := firstStreamName(eventName, streamStringField(payload, "type"))
	switch eventType {
	case "response.output_text.delta", "output_text.delta":
		p.appendText(streamStringField(payload, "delta"))
	case "response.reasoning.delta", "response.reasoning_text.delta", "response.reasoning_summary_text.delta":
		p.appendReasoning(streamStringField(payload, "delta"))
	case "response.completed", "response.incomplete":
		p.terminal = true
	case "response.output_item.added":
		item, _ := payload["item"].(map[string]any)
		if streamStringField(item, "type") == "function_call" {
			index := streamIntField(payload, "output_index", len(p.toolCalls))
			p.setToolCall(index, firstRawStreamString(streamStringField(item, "call_id"), streamStringField(item, "id")), streamStringField(item, "name"), streamStringField(item, "arguments"))
		}
	case "response.function_call_arguments.delta":
		p.toolCall(p.responseToolCallIndex(payload)).arguments += streamStringField(payload, "delta")
	case "response.function_call_arguments.done":
		if arguments := streamStringField(payload, "arguments"); arguments != "" {
			p.toolCall(p.responseToolCallIndex(payload)).arguments = arguments
		}
	case "response.failed":
		p.terminal = true
		response, _ := payload["response"].(map[string]any)
		errorValue, _ := response["error"].(map[string]any)
		message := strings.TrimSpace(streamStringField(errorValue, "message"))
		if message == "" {
			message = "Responses 上游返回失败"
		}
		p.err = errors.New(message)
	}
}

func (p *streamingAgentParser) consumeChatCompletionEvent(payload map[string]any) {
	choices, _ := payload["choices"].([]any)
	for _, value := range choices {
		choice, _ := value.(map[string]any)
		if streamStringField(choice, "finish_reason") != "" {
			p.terminal = true
		}
		delta, _ := choice["delta"].(map[string]any)
		p.appendText(streamContentText(delta["content"]))
		p.appendReasoning(firstRawStreamString(streamStringField(delta, "reasoning_content"), streamStringField(delta, "reasoning"), streamStringField(delta, "reasoning_text")))
		calls, _ := delta["tool_calls"].([]any)
		for fallback, toolValue := range calls {
			tool, _ := toolValue.(map[string]any)
			function, _ := tool["function"].(map[string]any)
			current := p.toolCall(streamIntField(tool, "index", fallback))
			if id := streamStringField(tool, "id"); id != "" {
				current.id = id
			}
			if name := streamStringField(function, "name"); name != "" {
				current.name += name
			}
			current.arguments += streamStringField(function, "arguments")
		}
	}
}

func (p *streamingAgentParser) consumeClaudeEvent(payload map[string]any) {
	switch streamStringField(payload, "type") {
	case "content_block_start":
		block, _ := payload["content_block"].(map[string]any)
		index := streamIntField(payload, "index", len(p.toolCalls))
		switch streamStringField(block, "type") {
		case "text":
			p.appendText(streamStringField(block, "text"))
		case "thinking":
			p.appendReasoning(firstRawStreamString(streamStringField(block, "thinking"), streamStringField(block, "text")))
		case "tool_use":
			arguments := ""
			if input := block["input"]; input != nil {
				if encoded, err := json.Marshal(input); err == nil && string(encoded) != "{}" && string(encoded) != "null" {
					arguments = string(encoded)
				}
			}
			p.setToolCall(index, streamStringField(block, "id"), streamStringField(block, "name"), arguments)
		}
	case "content_block_delta":
		delta, _ := payload["delta"].(map[string]any)
		index := streamIntField(payload, "index", len(p.toolCalls)-1)
		switch streamStringField(delta, "type") {
		case "text_delta":
			p.appendText(streamStringField(delta, "text"))
		case "thinking_delta":
			p.appendReasoning(firstRawStreamString(streamStringField(delta, "thinking"), streamStringField(delta, "text")))
		case "input_json_delta":
			p.toolCall(index).arguments += streamStringField(delta, "partial_json")
		}
	case "message_delta":
		delta, _ := payload["delta"].(map[string]any)
		if streamStringField(delta, "stop_reason") != "" {
			p.terminal = true
		}
	case "message_stop":
		p.terminal = true
	case "error":
		errValue, _ := payload["error"].(map[string]any)
		message := strings.TrimSpace(streamStringField(errValue, "message"))
		if message == "" {
			message = "Claude 上游返回失败"
		}
		p.err = errors.New(message)
	}
}

func (p *streamingAgentParser) appendText(delta string) {
	if delta == "" {
		return
	}
	p.text.WriteString(delta)
	if p.emit != nil {
		p.emit(delta)
	}
}

func (p *streamingAgentParser) appendReasoning(delta string) {
	if delta == "" {
		return
	}
	p.reasoning.WriteString(delta)
}

func (p *streamingAgentParser) result() (map[string]any, error) {
	if p == nil {
		return nil, errors.New("流式文本解析器无效")
	}
	if p.err != nil {
		return nil, p.err
	}
	if !p.terminal {
		return nil, errors.New("上游流式响应提前中断：未收到结束标记")
	}
	parsed := map[string]any{"mode": "text", "text": p.text.String()}
	if p.reasoning.Len() > 0 {
		parsed["reasoning"] = p.reasoning.String()
	}
	if len(p.usage) > 0 {
		parsed["usage"] = p.usage
	}
	if calls := p.toolCallList(); len(calls) > 0 {
		parsed["toolCalls"] = calls
	}
	return parsed, nil
}

func (p *streamingAgentParser) toolCall(index int) *streamingToolCall {
	if index < 0 {
		index = 0
	}
	if p.toolCalls == nil {
		p.toolCalls = map[int]*streamingToolCall{}
	}
	if p.toolCalls[index] == nil {
		p.toolCalls[index] = &streamingToolCall{}
	}
	return p.toolCalls[index]
}

func (p *streamingAgentParser) setToolCall(index int, id, name, arguments string) {
	call := p.toolCall(index)
	call.id = id
	call.name = name
	call.arguments = arguments
}

func (p *streamingAgentParser) responseToolCallIndex(payload map[string]any) int {
	itemID := firstRawStreamString(streamStringField(payload, "item_id"), streamStringField(payload, "call_id"))
	if itemID != "" {
		for index, call := range p.toolCalls {
			if call != nil && call.id == itemID {
				return index
			}
		}
	}
	return streamIntField(payload, "output_index", len(p.toolCalls))
}

func (p *streamingAgentParser) toolCallList() []any {
	if len(p.toolCalls) == 0 {
		return nil
	}
	indices := make([]int, 0, len(p.toolCalls))
	for index, call := range p.toolCalls {
		if call == nil || strings.TrimSpace(call.name) == "" {
			continue
		}
		indices = append(indices, index)
	}
	sort.Ints(indices)
	calls := make([]any, 0, len(indices))
	for _, index := range indices {
		call := p.toolCalls[index]
		calls = append(calls, map[string]any{
			"id":        call.id,
			"name":      call.name,
			"arguments": call.arguments,
			"type":      "function",
			"function":  map[string]any{"name": call.name, "arguments": call.arguments},
		})
	}
	return calls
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
