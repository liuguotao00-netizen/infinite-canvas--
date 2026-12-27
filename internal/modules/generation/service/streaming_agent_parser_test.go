package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
)

func TestStreamingAgentParserEmitsReasoningAndText(t *testing.T) {
	var text strings.Builder
	var reasoning strings.Builder
	parser := NewStreamingAgentParser(protocol.TextWireChatCompletion, func(delta string) { text.WriteString(delta) }, func(delta string) { reasoning.WriteString(delta) })
	parser.Consume("text/event-stream", []byte(`data: {"choices":[{"delta":{"reasoning_content":"思","content":"答"},"finish_reason":null}]}`+"\n\n"))
	parser.Consume("text/event-stream", []byte(`data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`+"\n\n"))
	parser.Flush()
	result, err := parser.Result()
	if err != nil {
		t.Fatal(err)
	}
	if reasoning.String() != "思" || text.String() != "答" || result["text"] != "答" || result["reasoning"] != "思" {
		t.Fatalf("result=%#v text=%q reasoning=%q", result, text.String(), reasoning.String())
	}
}

func TestStreamingAgentParserRejectsTruncatedOutput(t *testing.T) {
	parser := NewStreamingAgentParser(protocol.TextWireChatCompletion, nil, nil)
	parser.Consume("text/event-stream", []byte(`data: {"choices":[{"delta":{"content":"截断"},"finish_reason":"length"}]}`+"\n\n"))
	parser.Flush()
	_, err := parser.Result()
	if err == nil {
		t.Fatal("expected output_incomplete error")
	}
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonOutputIncomplete {
		t.Fatalf("err = %#v", err)
	}
}

func TestStreamingAgentParserPreservesMalformedToolArgumentsAndIgnoresBodyJSON(t *testing.T) {
	parser := NewStreamingAgentParser(protocol.TextWireChatCompletion, nil, nil)
	parser.Consume("text/event-stream", []byte(`data: {"choices":[{"delta":{"content":"{\"tool_calls\":[{\"name\":\"get_node\"}]}","tool_calls":[{"index":0,"id":"call-bad","function":{"name":"get_node","arguments":"{\"nodeId\":"}}]},"finish_reason":null}]}`+"\n\n"))
	parser.Consume("text/event-stream", []byte(`data: {"choices":[{"delta":{"tool_calls":[{"index":1,"id":"call-arr","function":{"name":"get_node","arguments":"[1,2]"}}]},"finish_reason":"tool_calls"}]}`+"\n\n"))
	parser.Flush()
	result, err := parser.Result()
	if err != nil {
		t.Fatal(err)
	}
	text, _ := result["text"].(string)
	if !strings.Contains(text, "tool_calls") {
		t.Fatalf("正文应完整保留: %q", text)
	}
	calls, _ := result["toolCalls"].([]any)
	if len(calls) != 2 {
		t.Fatalf("只应产生原生工具调用: %#v", result["toolCalls"])
	}
	first, _ := calls[0].(map[string]any)
	if first["id"] != "call-bad" || first["argumentsError"] != "invalid_json" {
		t.Fatalf("非法 JSON 参数状态丢失: %#v", first)
	}
	second, _ := calls[1].(map[string]any)
	if second["id"] != "call-arr" || second["argumentsError"] != "not_object" {
		t.Fatalf("非对象参数状态丢失: %#v", second)
	}
}

func TestStreamingAgentParserGeminiThoughtSignature(t *testing.T) {
	parser := NewStreamingAgentParser("gemini", nil, nil)
	parser.Consume("text/event-stream", []byte(`data: {"candidates":[{"content":{"parts":[{"text":"思考","thought":true},{"functionCall":{"name":"lookup","args":{"q":"x"}},"thoughtSignature":"sig-1"}]}}]}`+"\n\n"))
	parser.Consume("text/event-stream", []byte(`data: {"candidates":[{"content":{"parts":[]},"finishReason":"STOP"}]}`+"\n\n"))
	parser.Flush()
	result, err := parser.Result()
	if err != nil {
		t.Fatal(err)
	}
	calls, _ := result["toolCalls"].([]any)
	if len(calls) != 1 {
		t.Fatalf("toolCalls = %#v", result["toolCalls"])
	}
	call, _ := calls[0].(map[string]any)
	if call["thoughtSignature"] != "sig-1" {
		t.Fatalf("call = %#v", call)
	}
	if id, _ := call["id"].(string); len(id) != len("call_")+16 || id[:5] != "call_" {
		t.Fatalf("gemini synthetic id = %q", call["id"])
	}
	if items, _ := result["responseItems"].([]map[string]any); len(items) != 2 {
		t.Fatalf("responseItems = %#v", result["responseItems"])
	}

	// Gemini 原生提供 functionCall.id 时必须原样保留，不得被合成 ID 覆盖。
	nativeParser := NewStreamingAgentParser("gemini", nil, nil)
	nativeParser.Consume("text/event-stream", []byte(`data: {"candidates":[{"content":{"parts":[{"functionCall":{"id":"gem-call-native-99","name":"lookup","args":{"q":"x"}}}]},"finishReason":"STOP"}]}`+"\n\n"))
	nativeParser.Flush()
	nativeRes, err := nativeParser.Result()
	if err != nil {
		t.Fatal(err)
	}
	nativeCalls, _ := nativeRes["toolCalls"].([]any)
	if len(nativeCalls) != 1 || nativeCalls[0].(map[string]any)["id"] != "gem-call-native-99" {
		t.Fatalf("native gemini functionCall.id must be preserved, got %#v", nativeCalls)
	}
}

func TestStreamingAgentParserAllNativeProtocolsMalformedAndBodyJSON(t *testing.T) {
	bodyJSON := `{"tool_calls":[{"id":"fake","type":"function","function":{"name":"get_node","arguments":"{}"}}],"actions":[{"tool":"create_text_node"}]}`
	encode := func(payload any) string {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	frames := func(events ...string) []byte {
		var builder strings.Builder
		for _, payload := range events {
			builder.WriteString("data: " + payload + "\n\n")
		}
		return []byte(builder.String())
	}
	tests := []struct {
		name       string
		wire       string
		stream     []byte
		wantID     string
		wantIDFunc func(t *testing.T, id string)
		wantArgs   string
		wantError  string
	}{
		{
			name: "chat",
			wire: protocol.TextWireChatCompletion,
			stream: frames(
				encode(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{
					"content":    bodyJSON,
					"tool_calls": []any{map[string]any{"index": 0, "id": "call-chat", "function": map[string]any{"name": "get_node", "arguments": `{"nodeId":`}}},
				}, "finish_reason": nil}}}),
				encode(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{}, "finish_reason": "tool_calls"}}}),
			),
			wantID: "call-chat", wantArgs: `{"nodeId":`, wantError: "invalid_json",
		},
		{
			name: "responses",
			wire: protocol.TextWireResponses,
			stream: frames(
				encode(map[string]any{"type": "response.output_text.delta", "delta": bodyJSON}),
				encode(map[string]any{"type": "response.output_item.added", "output_index": 0, "item": map[string]any{"id": "fc_1", "type": "function_call", "call_id": "call-resp", "name": "get_node", "arguments": ""}}),
				encode(map[string]any{"type": "response.function_call_arguments.delta", "item_id": "fc_1", "output_index": 0, "delta": `{"nodeId":`}),
				encode(map[string]any{"type": "response.output_item.done", "output_index": 0, "item": map[string]any{"id": "fc_1", "type": "function_call", "call_id": "call-resp", "name": "get_node", "arguments": `{"nodeId":`}}),
				encode(map[string]any{"type": "response.completed", "response": map[string]any{"status": "completed", "output": []any{map[string]any{"id": "fc_1", "type": "function_call", "call_id": "call-resp", "name": "get_node", "arguments": `{"nodeId":`}}}}),
			),
			wantID: "call-resp", wantArgs: `{"nodeId":`, wantError: "invalid_json",
		},
		{
			name: "claude",
			wire: protocol.TextWireClaude,
			stream: frames(
				encode(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}}),
				encode(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": bodyJSON}}),
				encode(map[string]any{"type": "content_block_start", "index": 1, "content_block": map[string]any{"type": "tool_use", "id": "call-claude", "name": "get_node", "input": map[string]any{"nodeId": "stale"}}}),
				encode(map[string]any{"type": "content_block_delta", "index": 1, "delta": map[string]any{"type": "input_json_delta", "partial_json": `{"nodeId":"n1"}`}}),
				encode(map[string]any{"type": "content_block_stop", "index": 1}),
				encode(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "tool_use"}}),
				encode(map[string]any{"type": "message_stop"}),
			),
			wantID: "call-claude", wantArgs: `{"nodeId":"n1"}`,
		},
		{
			name: "gemini",
			wire: "gemini",
			stream: frames(
				encode(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{
					map[string]any{"text": bodyJSON},
					map[string]any{"functionCall": map[string]any{"name": "get_node", "args": map[string]any{"nodeId": "n1"}}},
				}}}}}),
				encode(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{}}, "finishReason": "STOP"}}}),
			),
			wantArgs: `{"nodeId":"n1"}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			parser := NewStreamingAgentParser(tc.wire, nil)
			parser.Consume("text/event-stream", tc.stream)
			parser.Flush()
			result, err := parser.Result()
			if err != nil {
				t.Fatalf("解析失败: %v", err)
			}
			text, _ := result["text"].(string)
			if !strings.Contains(text, bodyJSON) {
				t.Fatalf("正文 JSON 应作为内容保留: %q", text)
			}
			calls, _ := result["toolCalls"].([]any)
			if len(calls) != 1 {
				t.Fatalf("只应产生原生工具调用: %#v", result["toolCalls"])
			}
			call, _ := calls[0].(map[string]any)
			if tc.wantID != "" && call["id"] != tc.wantID {
				t.Fatalf("native call id = %#v want %q", call["id"], tc.wantID)
			}
			if tc.wantID == "" {
				id, _ := call["id"].(string)
				if !strings.HasPrefix(id, "call_") || len(id) < 10 {
					t.Fatalf("gemini synthetic id missing: %#v", call["id"])
				}
			}
			if call["arguments"] != tc.wantArgs {
				t.Fatalf("arguments = %#v want %q", call["arguments"], tc.wantArgs)
			}
			if tc.wantError != "" && call["argumentsError"] != tc.wantError {
				t.Fatalf("argumentsError = %#v want %q", call["argumentsError"], tc.wantError)
			}
			if tc.wantError == "" && call["argumentsError"] != nil {
				t.Fatalf("合法参数不应标记错误: %#v", call["argumentsError"])
			}
		})
	}

	// Gemini 原生无 ID：不同参数/内容的合法调用生成不同合成 ID，避免被误判为同一调用重放。
	first := NewStreamingAgentParser("gemini", nil)
	first.Consume("text/event-stream", frames(encode(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"functionCall": map[string]any{"name": "get_node", "args": map[string]any{"nodeId": "n1"}}}}}, "finishReason": "STOP"}}})))
	first.Flush()
	second := NewStreamingAgentParser("gemini", nil)
	second.Consume("text/event-stream", frames(encode(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"functionCall": map[string]any{"name": "get_node", "args": map[string]any{"nodeId": "n2"}}}}}, "finishReason": "STOP"}}})))
	second.Flush()
	firstResult, _ := first.Result()
	secondResult, _ := second.Result()
	firstCall := firstResult["toolCalls"].([]any)[0].(map[string]any)
	secondCall := secondResult["toolCalls"].([]any)[0].(map[string]any)
	if firstCall["id"] == secondCall["id"] || firstCall["id"] == "call_0" {
		t.Fatalf("gemini 合成调用 ID 不能固定复用: first=%v second=%v", firstCall["id"], secondCall["id"])
	}
}

func TestStreamingAgentParserAllNativeProtocolsRejectTruncation(t *testing.T) {
	tests := []struct {
		name   string
		wire   string
		stream string
	}{
		{"chat finish length", protocol.TextWireChatCompletion, `data: {"choices":[{"delta":{"content":"截断","tool_calls":[{"index":0,"id":"call-1","function":{"name":"get_node","arguments":"{}"}}]},"finish_reason":"length"}]}` + "\n\n"},
		{"responses incomplete", protocol.TextWireResponses, `event: response.incomplete` + "\n" + `data: {"type":"response.incomplete","response":{"status":"incomplete","output":[{"type":"function_call","call_id":"call-1","name":"get_node","arguments":"{}"}]}}` + "\n\n"},
		{"claude max tokens", protocol.TextWireClaude, `data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"call-1","name":"get_node","input":{}}}` + "\n\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"max_tokens\"}}\n\n"},
		{"gemini max tokens", "gemini", `data: {"candidates":[{"content":{"parts":[{"functionCall":{"name":"get_node","args":{}}}]},"finishReason":"MAX_TOKENS"}]}` + "\n\n"},
		{"chat missing terminal", protocol.TextWireChatCompletion, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call-1","function":{"name":"get_node","arguments":"{}"}}]},"finish_reason":null}]}` + "\n\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			parser := NewStreamingAgentParser(tc.wire, nil)
			parser.Consume("text/event-stream", []byte(tc.stream))
			parser.Flush()
			result, err := parser.Result()
			var appErr *kernel.AppError
			if result != nil || !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonOutputIncomplete {
				t.Fatalf("截断流必须整步拒绝且不返回工具调用: result=%#v err=%#v", result, err)
			}
		})
	}
}

func TestStreamingAgentParserRejectsEmptyToolCallName(t *testing.T) {
	tests := []struct {
		name   string
		wire   string
		stream string
	}{
		{
			name:   "chat empty name",
			wire:   protocol.TextWireChatCompletion,
			stream: `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call-empty","function":{"name":"   ","arguments":"{\"q\":\"x\"}"}}]},"finish_reason":"tool_calls"}]}` + "\n\n",
		},
		{
			name:   "responses empty name",
			wire:   protocol.TextWireResponses,
			stream: `data: {"type":"response.completed","response":{"status":"completed","output":[{"id":"fc_1","type":"function_call","call_id":"call-resp-empty","name":"","arguments":"{}"}]}}` + "\n\n",
		},
		{
			name: "claude empty name",
			wire: protocol.TextWireClaude,
			stream: `data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"call-claude-empty","name":"","input":{}}}` + "\n\n" +
				`data: {"type":"message_stop"}` + "\n\n",
		},
		{
			name:   "gemini empty name",
			wire:   "gemini",
			stream: `data: {"candidates":[{"content":{"parts":[{"functionCall":{"name":" ","args":{"q":"x"}}}]},"finishReason":"STOP"}]}` + "\n\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			parser := NewStreamingAgentParser(tc.wire, nil)
			parser.Consume("text/event-stream", []byte(tc.stream))
			parser.Flush()
			result, err := parser.Result()
			var appErr *kernel.AppError
			if result != nil || !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonOutputIncomplete {
				t.Fatalf("空名称工具调用必须显式报错且不返回结果: result=%#v err=%#v", result, err)
			}
		})
	}
}
