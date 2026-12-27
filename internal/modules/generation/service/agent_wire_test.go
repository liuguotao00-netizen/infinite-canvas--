package service

import (
	"errors"
	"testing"

	channelssvc "mfncanvas/internal/modules/channels/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
)

func testAgentWireInput() channelssvc.Input {
	return channelssvc.Input{
		SystemPrompt: "你是测试助手",
		Messages: []channelssvc.TextMessage{
			{Role: "user", Content: "hello"},
		},
		Tools: []map[string]any{
			{
				"type": "function",
				"function": map[string]any{
					"name":        "lookup",
					"description": "lookup something",
					"parameters":  map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}},
				},
			},
		},
		ToolChoice:     "auto",
		ResponseFormat: map[string]any{"type": "object", "properties": map[string]any{}},
		PromptCacheKey: "cloud-agent:test",
	}
}

func TestBuildAgentRequestWires(t *testing.T) {
	input := testAgentWireInput()

	chat, err := BuildAgentRequest(input, protocol.TextWireChatCompletion)
	if err != nil {
		t.Fatal(err)
	}
	chatBody, _ := chat["chatCompletion"].(map[string]any)
	if chatBody == nil || chatBody["prompt_cache_key"] != "cloud-agent:test" {
		t.Fatalf("chat body = %#v", chat)
	}
	if _, ok := chatBody["response_format"]; !ok {
		t.Fatalf("chat body missing response_format: %#v", chatBody)
	}

	responses, err := BuildAgentRequest(input, protocol.TextWireResponses)
	if err != nil {
		t.Fatal(err)
	}
	responseBody, _ := responses["responses"].(map[string]any)
	if responseBody == nil || responseBody["instructions"] != "你是测试助手" || responseBody["prompt_cache_key"] != "cloud-agent:test" {
		t.Fatalf("responses body = %#v", responses)
	}

	claude, err := BuildAgentRequest(input, protocol.TextWireClaude)
	if err == nil {
		t.Fatal("claude wire should reject structured response_format in native mode")
	}
	_ = claude

	input.ResponseFormat = nil
	claude, err = BuildAgentRequest(input, protocol.TextWireClaude)
	if err != nil {
		t.Fatal(err)
	}
	claudeBody, _ := claude["claude"].(map[string]any)
	if claudeBody == nil || claudeBody["system"] != "你是测试助手" {
		t.Fatalf("claude body = %#v", claude)
	}
	tools, _ := claudeBody["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("claude tools = %#v", claudeBody["tools"])
	}

	gemini, err := BuildAgentRequest(testAgentWireInput(), "gemini")
	if err != nil {
		t.Fatal(err)
	}
	geminiBody, _ := gemini["gemini"].(map[string]any)
	if geminiBody == nil || geminiBody["systemInstruction"] == nil || geminiBody["generationConfig"] == nil {
		t.Fatalf("gemini body = %#v", gemini)
	}
	if _, err := BuildAgentRequest(testAgentWireInput(), "unknown-wire"); err == nil {
		t.Fatal("unknown agent wire must be rejected instead of multi-format fallback")
	}
}

func TestAgentResponseItemsAndPromptCacheRejection(t *testing.T) {
	if items := ExtractAgentResponseItems(protocol.TextWireResponses, []byte(`{"output":[{"type":"message","content":"ok"}]}`)); len(items) != 1 {
		t.Fatalf("responses items = %#v", items)
	}
	if items := ExtractAgentResponseItems("gemini", []byte(`{"candidates":[{"content":{"parts":[{"text":"hi"}]}}]}`)); len(items) != 1 {
		t.Fatalf("gemini items = %#v", items)
	}
	if !IsPromptCacheKeyRejected(ProtocolHTTPStatusError{StatusCode: 400, Body: `{"error":"unknown field prompt_cache_key"}`}) {
		t.Fatal("expected prompt_cache_key rejection")
	}
	if IsPromptCacheKeyRejected(ProtocolHTTPStatusError{StatusCode: 500, Body: "prompt_cache_key"}) {
		t.Fatal("500 should not trigger prompt cache retry")
	}
}

func TestBuildGeminiAgentBodyMergesAdjacentToolResponsesAndToolCallResultMapRejectsEmptyName(t *testing.T) {
	input := channelssvc.Input{
		Messages: []channelssvc.TextMessage{
			{Role: "user", Content: "查状态和节点"},
			{Role: "assistant", ToolCalls: []channelssvc.TextToolCall{
				{ID: "c1", Name: "get_state", Arguments: "{}"},
				{ID: "c2", Name: "get_node", Arguments: `{"id":"n1"}`},
			}},
			{Role: "tool", Name: "get_state", ToolCallID: "c1", Content: `{"ok":true}`},
			{Role: "tool", Name: "get_node", ToolCallID: "c2", Content: `{"id":"n1"}`},
		},
	}
	req, err := BuildAgentRequest(input, protocol.TextWireGemini)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := req["gemini"].(map[string]any)
	contents, _ := body["contents"].([]any)
	if len(contents) != 3 {
		t.Fatalf("expected adjacent tool responses merged into 3 turns, got %d: %#v", len(contents), contents)
	}
	lastTurn, _ := contents[2].(map[string]any)
	parts, _ := lastTurn["parts"].([]any)
	if lastTurn["role"] != "user" || len(parts) != 2 {
		t.Fatalf("merged turn = %#v", lastTurn)
	}

	// ToolCallResultMap 遇到空名称工具调用必须显式返回可重试的 ReasonOutputIncomplete，绝不静默吞丢。
	calls, callErr := ToolCallResultMap([]protocol.AgentToolCall{
		{ID: "c1", Name: "get_state", Arguments: "{}"},
		{ID: "c2", Name: "   ", Arguments: "{}"},
	})
	var appErr *kernel.AppError
	if calls != nil || !errors.As(callErr, &appErr) || appErr.Reason != kernel.ReasonOutputIncomplete || !appErr.Retryable {
		t.Fatalf("empty tool call name must fail with retryable ReasonOutputIncomplete, got calls=%#v err=%#v", calls, callErr)
	}
}
