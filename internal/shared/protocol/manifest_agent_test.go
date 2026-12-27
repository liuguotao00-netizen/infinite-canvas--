package protocol

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestManifestAgentMapsRequestAndResponse(t *testing.T) {
	manifest := []byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"agent-test","version":"1.0.0","name":"Agent Test","author":"Test","documentation":"# Agent Test",
		"contributes":{"providers":[{"id":"agent-test","label":"Agent Test","capabilities":["text"],"scopes":["agent"],"create":{"method":"POST","path":"/create"},"agent":{"method":"POST","path":"/messages","body":{"model":{"$ref":"request.model"},"messages":{"$ref":"request.extra.agent.chatCompletion.messages"},"tools":{"$ref":"request.extra.agent.chatCompletion.tools"},"tool_choice":{"$ref":"request.extra.agent.chatCompletion.tool_choice"}}},"agentResponse":{"textPaths":["choices.0.message.content"],"toolCallsPath":"choices.0.message.tool_calls","toolCallIdPaths":["id"],"toolCallNamePaths":["function.name"],"toolCallArgumentsPaths":["function.arguments"]},"response":{}}]}
	}`)
	adapter, err := LoadManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	agent, ok := adapter.(AgentAdapter)
	if !ok {
		t.Fatal("manifest adapter does not expose AgentAdapter")
	}
	request := map[string]any{
		"chatCompletion": map[string]any{
			"messages":    []any{map[string]any{"role": "user", "content": "hello"}},
			"tools":       []any{map[string]any{"type": "function"}},
			"tool_choice": "required",
		},
		"responses": map[string]any{},
	}
	spec, err := agent.BuildAgent(context.Background(), AgentRequestContext{Model: "model-a", Request: request})
	if err != nil {
		t.Fatal(err)
	}
	body, ok := spec.Body.(map[string]any)
	if !ok || body["model"] != "model-a" {
		t.Fatalf("request body = %#v", spec.Body)
	}
	if _, ok := body["messages"].([]any); !ok {
		t.Fatalf("messages were not mapped: %#v", body)
	}
	result, err := agent.ParseAgent(context.Background(), []byte(`{"choices":[{"message":{"content":"answer","tool_calls":[{"id":"call-1","function":{"name":"search","arguments":"{\"q\":\"x\"}"}}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "answer" || len(result.ToolCalls) != 1 || result.ToolCalls[0].Name != "search" {
		t.Fatalf("agent result = %#v", result)
	}
	if !json.Valid([]byte(result.ToolCalls[0].Arguments)) {
		t.Fatalf("tool arguments are not JSON: %q", result.ToolCalls[0].Arguments)
	}

	result, err = agent.ParseAgent(context.Background(), []byte(`{"choices":[{"message":{"tool_calls":[{"id":"call-2","function":{"name":"search","arguments":{"q":"object"}}}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := result.ToolCalls[0].Arguments; got != `{"q":"object"}` {
		t.Fatalf("object tool arguments = %q", got)
	}

	// 参数解析失败保留原始文本与解析状态，不得被适配器当作合法空对象；截断响应直接拒绝。
	invalid, err := agent.ParseAgent(context.Background(), []byte(`{"choices":[{"message":{"tool_calls":[{"id":"call-bad","function":{"name":"search","arguments":"{broken"}}]}}]}`))
	if err != nil || len(invalid.ToolCalls) != 1 || invalid.ToolCalls[0].ArgumentsError != "invalid_json" || invalid.ToolCalls[0].Arguments != "{broken" {
		t.Fatalf("invalid arguments mapping = %#v err=%v", invalid, err)
	}
	nonObject, err := agent.ParseAgent(context.Background(), []byte(`{"choices":[{"message":{"tool_calls":[{"id":"call-arr","function":{"name":"search","arguments":"[1,2]"}}]}}]}`))
	if err != nil || len(nonObject.ToolCalls) != 1 || nonObject.ToolCalls[0].ArgumentsError != "not_object" {
		t.Fatalf("non-object arguments mapping = %#v err=%v", nonObject, err)
	}
	missingID, err := agent.ParseAgent(context.Background(), []byte(`{"choices":[{"message":{"tool_calls":[{"function":{"name":"search","arguments":"{}"}}]}}]}`))
	if err != nil || len(missingID.ToolCalls) != 1 || missingID.ToolCalls[0].ID != "" {
		t.Fatalf("missing native id must be preserved empty for structural rejection = %#v err=%v", missingID, err)
	}
	truncated, err := agent.ParseAgent(context.Background(), []byte(`{"choices":[{"finish_reason":"length","message":{"tool_calls":[{"id":"call-t","function":{"name":"search","arguments":"{}"}}]}}]}`))
	if err == nil || !strings.Contains(err.Error(), "截断") || len(truncated.ToolCalls) != 0 {
		t.Fatalf("truncated agent response must be rejected = %#v err=%v", truncated, err)
	}
	// 正文中的合法 JSON/tool_calls 示例只作为正文，不产生工具调用。
	bodyOnly, err := agent.ParseAgent(context.Background(), []byte(`{"choices":[{"message":{"content":"{\"actions\":[{\"tool\":\"create_text_node\",\"arguments\":{}}],\"tool_calls\":[{\"id\":\"fake\"}]}"}}]}`))
	if err != nil || len(bodyOnly.ToolCalls) != 0 || !strings.Contains(bodyOnly.Text, "actions") {
		t.Fatalf("body content must not become tool calls: %#v err=%v", bodyOnly, err)
	}
}

func TestManifestMapsSynchronousTextResponse(t *testing.T) {
	manifest := []byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"text-test","version":"1.0.0","name":"Text Test","author":"Test","documentation":"# Text Test",
		"contributes":{"providers":[{"id":"text-test","label":"Text Test","capabilities":["text"],"scopes":["canvas"],"create":{"method":"POST","path":"/chat","body":{"prompt":{"$ref":"request.prompt"}}},"response":{"textPaths":["choices.0.message.content"],"reasoningPaths":["choices.0.message.reasoning_content"]}}]}
	}`)
	adapter, err := LoadManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{Prompt: "hello"}})
	if err != nil || spec.Body == nil {
		t.Fatalf("build create = %#v, %v", spec, err)
	}
	result, err := adapter.ParseCreate(context.Background(), []byte(`{"choices":[{"message":{"content":"answer","reasoning_content":"thinking"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusSucceeded || result.Result == nil || result.Result.Text != "answer" || result.Result.Reasoning != "thinking" {
		t.Fatalf("text result = %#v", result)
	}
}

func TestManifestUsesOnlyUnifiedTopLevelContract(t *testing.T) {
	legacy := []byte(`{"apiVersion":"v1","metadata":{"id":"legacy","version":"1","name":"Legacy"},"create":{"method":"POST","path":"/tasks"},"response":{}}`)
	if _, err := LoadManifest(legacy); err == nil {
		t.Fatal("legacy protocol manifest was accepted")
	}
	canvasOnly := []byte(`{"apiVersion":"yingce.plugin/v1","id":"canvas-extension","name":"Canvas Extension","version":"1.0.0","contributes":{"canvasNodes":[{"id":"canvas-extension/node","label":"Node","defaultTitle":"Node","defaultSize":{"width":320,"height":200},"schema":{},"renderer":"declarative"}]}}`)
	if _, err := LoadManifest(canvasOnly); err != nil {
		t.Fatalf("providerless unified plugin was rejected: %v", err)
	}
	multi := []byte(`{"apiVersion":"yingce.plugin/v1","id":"multi-provider","name":"Multi Provider","version":"1.0.0","contributes":{"providers":[{"id":"multi-text","label":"Text","capabilities":["text"],"scopes":["canvas"],"create":{"method":"POST","path":"/text"},"response":{}},{"id":"multi-image","label":"Image","capabilities":["image"],"scopes":["canvas"],"create":{"method":"POST","path":"/image"},"response":{}}]}}`)
	adapters, err := LoadInstalledProviders(multi)
	if err != nil || len(adapters) != 2 || adapters[0].Metadata().ID != "multi-text" || adapters[1].Metadata().ID != "multi-image" {
		t.Fatalf("multi-provider load = %#v, %v", adapters, err)
	}
}
