package protocol

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"mfncanvas/internal/platform/kernel"
)

// TestParseAgentRejectsEmptyToolCallNameAcrossProtocols 验证四大官方文本协议非流式解析时：
//   - 遇到空名称工具调用显式返回 ReasonOutputIncomplete（Retryable=true），绝不静默吞掉；
//   - 普通文本、思考块（含带 thoughtSignature 的纯文本）等非工具内容块正常跳过不误报。
func TestParseAgentRejectsEmptyToolCallNameAcrossProtocols(t *testing.T) {
	tests := []struct {
		name, packageName, providerID string
		emptyNameBody                 string
		textOnlyBody                  string
	}{
		{
			name:          "openai-chat",
			packageName:   "openai-chat-completions.yingce-plugin",
			providerID:    "chat-completion",
			emptyNameBody: `{"choices":[{"message":{"tool_calls":[{"id":"call-1","type":"function","function":{"name":"","arguments":"{}"}}]}}]}`,
			textOnlyBody:  `{"choices":[{"message":{"content":"plain answer"}}]}`,
		},
		{
			name:          "openai-responses",
			packageName:   "openai-responses.yingce-plugin",
			providerID:    "openai-response",
			emptyNameBody: `{"status":"completed","output":[{"type":"message","id":"msg_1"},{"type":"function_call","call_id":"call-1","name":"   ","arguments":"{}"}]}`,
			textOnlyBody:  `{"status":"completed","output_text":"ok","output":[{"type":"reasoning","id":"rs_1"},{"type":"message","id":"msg_1"}]}`,
		},
		{
			name:          "anthropic",
			packageName:   "anthropic-messages.yingce-plugin",
			providerID:    "claude-api",
			emptyNameBody: `{"content":[{"type":"text","text":"hi"},{"type":"tool_use","id":"toolu_1","name":"","input":{}}]}`,
			textOnlyBody:  `{"content":[{"type":"thinking","thinking":"...","signature":"sig-1"},{"type":"text","text":"done"}]}`,
		},
		{
			name:          "gemini",
			packageName:   "google-gemini-generate-content.yingce-plugin",
			providerID:    "gemini-generate-content",
			emptyNameBody: `{"candidates":[{"content":{"parts":[{"functionCall":{"name":"","args":{"x":1}}}]},"finishReason":"STOP"}]}`,
			textOnlyBody:  `{"candidates":[{"content":{"parts":[{"text":"only text","thoughtSignature":"sig-text"}]},"finishReason":"STOP"}]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adapter := officialPackageAdapter(t, tt.packageName, tt.providerID)
			agent, ok := adapter.(AgentAdapter)
			if !ok {
				t.Fatalf("%s does not implement AgentAdapter", tt.providerID)
			}
			parsed, err := agent.ParseAgent(context.Background(), []byte(tt.emptyNameBody))
			var appErr *kernel.AppError
			if err == nil || !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonOutputIncomplete || !appErr.Retryable {
				t.Fatalf("empty tool call name must return retryable ReasonOutputIncomplete, got parsed=%#v err=%#v", parsed, err)
			}
			parsed, err = agent.ParseAgent(context.Background(), []byte(tt.textOnlyBody))
			if err != nil || len(parsed.ToolCalls) != 0 {
				t.Fatalf("non-tool blocks must not trigger empty-name error: parsed=%#v err=%v", parsed, err)
			}
		})
	}
}

// TestGeminiPluginSchemaRefExpansionAndThoughtTextAggregation 验证官方 google-gemini-generate-content.yingce-plugin：
//  1. 插件包 manifest 参数映射为 responseMimeType / responseJsonSchema；
//  2. JSON Schema 清洗支持展开本地 $ref/$defs/definitions 并剔除非法关键字（不退化为空对象），同时防护循环 $ref；
//  3. 非流式响应当 parts[0] 为 thought 或 functionCall 时仍能完整聚合全部非 thought 正文 parts 与思考 parts；
//  4. 多工具调用响应可完整解析多个调用并保留原生 ID / 为缺省 ID 生成独立合成 ID。
func TestGeminiPluginSchemaRefExpansionAndThoughtTextAggregation(t *testing.T) {
	rawPkg, err := os.ReadFile(officialPluginPackageFile(t, "google-gemini-generate-content.yingce-plugin"))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := ParsePluginPackage(rawPkg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(pkg.ManifestRaw), `"mapping": "response_format/text"`) {
		t.Fatal("gemini manifest still contains invalid response_format/text mapping")
	}
	if !strings.Contains(string(pkg.ManifestRaw), "responseJsonSchema") {
		t.Fatal("gemini manifest must document generationConfig.responseJsonSchema mapping")
	}

	adapter := officialPackageAdapter(t, "google-gemini-generate-content.yingce-plugin", "gemini-generate-content")
	agent, ok := adapter.(AgentAdapter)
	if !ok {
		t.Fatal("gemini adapter must implement AgentAdapter")
	}

	reqBody := map[string]any{
		"gemini": map[string]any{
			"contents": []any{
				map[string]any{"role": "user", "parts": []any{map[string]any{"text": "帮我查画布状态"}}},
			},
			"tools": []any{
				map[string]any{
					"functionDeclarations": []any{
						map[string]any{
							"name": "create_plan",
							"parameters": map[string]any{
								"$schema":              "https://json-schema.org/draft/2020-12/schema",
								"type":                 "object",
								"additionalProperties": false,
								"strict":               true,
								"$defs": map[string]any{
									"Step": map[string]any{
										"type":                 "object",
										"additionalProperties": false,
										"properties": map[string]any{
											"title": map[string]any{"type": "string", "$comment": "drop me"},
										},
										"required": []any{"title"},
									},
									"RecursiveNode": map[string]any{
										"type": "object",
										"properties": map[string]any{
											"label": map[string]any{"type": "string"},
											"next":  map[string]any{"$ref": "#/$defs/RecursiveNode"},
										},
									},
								},
								"properties": map[string]any{
									"step": map[string]any{
										"$ref":        "#/$defs/Step",
										"description": "single step",
									},
									"chain": map[string]any{
										"$ref": "#/$defs/RecursiveNode",
									},
								},
								"required": []any{"step"},
							},
						},
					},
				},
			},
			"generationConfig": map[string]any{
				"maxOutputTokens": 2048,
				"responseJsonSchema": map[string]any{
					"$schema":              "http://json-schema.org/draft-07/schema#",
					"$id":                  "https://example.com/plan.json",
					"type":                 "object",
					"additionalProperties": false,
					"definitions": map[string]any{
						"StepItem": map[string]any{
							"type":                 "object",
							"additionalProperties": false,
							"properties": map[string]any{
								"title": map[string]any{"type": "string"},
							},
						},
					},
					"properties": map[string]any{
						"steps": map[string]any{
							"type":  "array",
							"items": map[string]any{"$ref": "#/definitions/StepItem"},
						},
					},
					"required": []any{"steps"},
				},
			},
		},
	}

	spec, err := agent.BuildAgent(context.Background(), AgentRequestContext{Model: "gemini-2.5-pro", Request: reqBody})
	if err != nil {
		t.Fatal(err)
	}
	body := manifestTestBody(t, spec)

	// 1. responseJsonSchema 展开 #/definitions/StepItem 并剔除非合法关键字与 definitions。
	genConfig, _ := body["generationConfig"].(map[string]any)
	if genConfig["responseMimeType"] != "application/json" {
		t.Fatalf("responseMimeType = %#v, want application/json", genConfig["responseMimeType"])
	}
	jsonSchema, _ := genConfig["responseJsonSchema"].(map[string]any)
	if jsonSchema == nil || jsonSchema["type"] != "object" {
		t.Fatalf("responseJsonSchema = %#v", jsonSchema)
	}
	for _, forbidden := range []string{"$schema", "$id", "strict", "additionalProperties", "definitions"} {
		if _, exists := jsonSchema[forbidden]; exists {
			t.Fatalf("forbidden JSON Schema keyword %q leaked into responseJsonSchema: %#v", forbidden, jsonSchema)
		}
	}
	props, _ := jsonSchema["properties"].(map[string]any)
	steps, _ := props["steps"].(map[string]any)
	items, _ := steps["items"].(map[string]any)
	itemProps, _ := items["properties"].(map[string]any)
	if items["type"] != "object" || itemProps["title"] == nil {
		t.Fatalf("$ref #/definitions/StepItem must be expanded, got %#v", items)
	}
	if _, exists := items["additionalProperties"]; exists {
		t.Fatalf("nested additionalProperties must be stripped: %#v", items)
	}

	// 2. 工具参数中 $defs/$ref 必须被完整展开（保留 sibling description），循环 $ref 不栈溢出且保留类型提示。
	tools, _ := body["tools"].([]any)
	toolObj, _ := tools[0].(map[string]any)
	decls, _ := toolObj["functionDeclarations"].([]any)
	decl, _ := decls[0].(map[string]any)
	params, _ := decl["parameters"].(map[string]any)
	for _, forbidden := range []string{"$schema", "strict", "additionalProperties", "$defs"} {
		if _, exists := params[forbidden]; exists {
			t.Fatalf("forbidden keyword %q leaked into tool parameters: %#v", forbidden, params)
		}
	}
	paramProps, _ := params["properties"].(map[string]any)
	stepProp, _ := paramProps["step"].(map[string]any)
	stepPropFields, _ := stepProp["properties"].(map[string]any)
	if stepProp["type"] != "object" || stepProp["description"] != "single step" || stepPropFields["title"] == nil {
		t.Fatalf("$ref #/$defs/Step must expand with sibling description, got %#v", stepProp)
	}
	titleProp, _ := stepPropFields["title"].(map[string]any)
	if _, hasComment := titleProp["$comment"]; hasComment {
		t.Fatalf("$comment must be stripped in expanded $ref: %#v", titleProp)
	}
	chainProp, _ := paramProps["chain"].(map[string]any)
	chainFields, _ := chainProp["properties"].(map[string]any)
	nextProp, _ := chainFields["next"].(map[string]any)
	if chainProp["type"] != "object" || chainFields["label"] == nil || nextProp["type"] != "object" {
		t.Fatalf("recursive $ref must terminate safely with object fallback, got %#v", chainProp)
	}

	// 3. 非流式当 parts[0] 为 thought 且后跟 functionCall + 多段正文时，必须完整聚合所有非 thought 正文与思考。
	thoughtFirstResp := `{"candidates":[{"content":{"parts":[{"text":"先分析画布","thought":true},{"functionCall":{"id":"gem-native-1","name":"get_state","args":{}}},{"text":"第一段正文"},{"text":"，第二段正文"},{"functionCall":{"name":"get_node","args":{"id":"n1"}}}]},"finishReason":"STOP"}]}`
	parsed, err := agent.ParseAgent(context.Background(), []byte(thoughtFirstResp))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Text != "第一段正文，第二段正文" {
		t.Fatalf("expected aggregated non-thought text parts, got %q", parsed.Text)
	}
	if parsed.Reasoning != "先分析画布" {
		t.Fatalf("expected aggregated thought reasoning, got %q", parsed.Reasoning)
	}
	if len(parsed.ToolCalls) != 2 || parsed.ToolCalls[0].ID != "gem-native-1" || parsed.ToolCalls[1].ID == "" || parsed.ToolCalls[1].ID == parsed.ToolCalls[0].ID {
		t.Fatalf("expected native id preserved and missing id synthesized distinctly, got %#v", parsed.ToolCalls)
	}
}
