package service

import (
	"fmt"
	"strings"

	channelssvc "mfncanvas/internal/modules/channels/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
)

// AgentWireForAdapter 从协议插件元数据识别 Agent 已知线格式。
func AgentWireForAdapter(adapter protocol.AgentAdapter) string {
	if adapter == nil {
		return ""
	}
	meta := adapter.Metadata()
	if wire := strings.TrimSpace(meta.AgentWire); wire != "" {
		return wire
	}
	if wire := protocol.TextWireForOperation(meta.Agent); wire != "" {
		return wire
	}
	return protocol.AgentWireForPath(protocol.OperationPath(meta.Agent))
}

// BuildAgentRequest 用后端统一的协议无关消息构建对应 Agent 协议请求体。
// 返回的 map key 为 chatCompletion / responses / claude / gemini，供协议插件模板引用。
func BuildAgentRequest(input channelssvc.Input, wire string) (map[string]any, error) {
	wire = strings.TrimSpace(wire)
	request := map[string]any{}
	switch wire {
	case protocol.TextWireGemini:
		body, err := buildGeminiAgentBody(input)
		if err != nil {
			return nil, err
		}
		request["gemini"] = body
		return request, nil
	case protocol.TextWireChatCompletion:
		request["chatCompletion"] = buildChatAgentBody(input)
		return request, nil
	case protocol.TextWireResponses:
		body, err := buildResponsesAgentBody(input)
		if err != nil {
			return nil, err
		}
		request["responses"] = body
		return request, nil
	case protocol.TextWireClaude:
		body, err := buildClaudeAgentBody(input, true)
		if err != nil {
			return nil, err
		}
		request["claude"] = body
		return request, nil
	default:
		// 线格式必须由工具声明或协议元数据明确给出，禁止为未知旧协议同时猜测多种请求体。
		return nil, fmt.Errorf("不支持的 Agent 线格式：%q", wire)
	}
}

func buildChatAgentBody(input channelssvc.Input) map[string]any {
	messages := make([]any, 0, len(input.Messages)+1)
	if strings.TrimSpace(input.SystemPrompt) != "" {
		messages = append(messages, map[string]any{"role": "system", "content": strings.TrimSpace(input.SystemPrompt)})
	}
	for _, message := range input.Messages {
		role := strings.ToLower(strings.TrimSpace(message.Role))
		if role == "" {
			continue
		}
		switch role {
		case "assistant":
			item := map[string]any{"role": "assistant", "content": chatContent(message.Content)}
			if strings.TrimSpace(message.ReasoningContent) != "" {
				item["reasoning_content"] = message.ReasoningContent
			}
			if len(message.ToolCalls) > 0 {
				calls := make([]any, 0, len(message.ToolCalls))
				for _, call := range message.ToolCalls {
					calls = append(calls, map[string]any{
						"id":   call.ID,
						"type": "function",
						"function": map[string]any{
							"name":      call.Name,
							"arguments": stringifyToolArguments(call.Arguments),
						},
					})
				}
				item["tool_calls"] = calls
			}
			messages = append(messages, item)
		case "tool":
			messages = append(messages, map[string]any{
				"role":         "tool",
				"content":      textOnlyContent(message.Content),
				"tool_call_id": message.ToolCallID,
				"name":         message.Name,
			})
		case "user", "system":
			messages = append(messages, map[string]any{"role": role, "content": chatContent(message.Content)})
		}
	}
	body := map[string]any{"messages": messages}
	if input.MaxOutputTokens > 0 {
		body["max_tokens"] = input.MaxOutputTokens
	}
	if len(input.Tools) > 0 {
		body["tools"] = input.Tools
		body["tool_choice"] = defaultAgentToolChoice(input.ToolChoice)
	}
	if len(input.ResponseFormat) > 0 {
		body["response_format"] = map[string]any{
			"type":        "json_schema",
			"json_schema": map[string]any{"name": "canvas_agent_actions", "schema": input.ResponseFormat},
		}
	}
	if strings.TrimSpace(input.PromptCacheKey) != "" {
		body["prompt_cache_key"] = strings.TrimSpace(input.PromptCacheKey)
	}
	return body
}

func buildResponsesAgentBody(input channelssvc.Input) (map[string]any, error) {
	body := map[string]any{"store": false}
	if input.MaxOutputTokens > 0 {
		body["max_output_tokens"] = input.MaxOutputTokens
	}
	instructions := strings.TrimSpace(input.SystemPrompt)
	if instructions != "" {
		body["instructions"] = instructions
	}
	inputItems := make([]any, 0, len(input.Messages))
	for _, message := range input.Messages {
		role := strings.ToLower(strings.TrimSpace(message.Role))
		switch role {
		case "assistant":
			if len(message.ResponseItems) > 0 {
				for _, item := range message.ResponseItems {
					inputItems = append(inputItems, item)
				}
				continue
			}
			if content := textOnlyContent(message.Content); content != "" {
				inputItems = append(inputItems, map[string]any{"role": "assistant", "content": content})
			}
			for _, call := range message.ToolCalls {
				inputItems = append(inputItems, map[string]any{
					"type":      "function_call",
					"call_id":   call.ID,
					"name":      call.Name,
					"arguments": stringifyToolArguments(call.Arguments),
				})
			}
		case "tool":
			inputItems = append(inputItems, map[string]any{
				"type":    "function_call_output",
				"call_id": message.ToolCallID,
				"output":  textOnlyContent(message.Content),
			})
		case "user", "system":
			inputItems = append(inputItems, map[string]any{
				"role":    role,
				"content": responsesContent(message.Content),
			})
		}
	}
	if len(inputItems) > 0 {
		body["input"] = inputItems
	}
	if len(input.Tools) > 0 {
		tools := make([]any, 0, len(input.Tools))
		for _, tool := range input.Tools {
			tools = append(tools, responsesToolDefinition(tool))
		}
		body["tools"] = tools
		body["tool_choice"] = defaultAgentToolChoice(input.ToolChoice)
	}
	if len(input.ResponseFormat) > 0 {
		body["text"] = map[string]any{
			"format": map[string]any{
				"type":   "json_schema",
				"name":   "canvas_agent_actions",
				"schema": input.ResponseFormat,
			},
		}
	}
	if strings.TrimSpace(input.PromptCacheKey) != "" {
		body["prompt_cache_key"] = strings.TrimSpace(input.PromptCacheKey)
	}
	return body, nil
}

func buildClaudeAgentBody(input channelssvc.Input, requireStructuredOutput bool) (map[string]any, error) {
	if requireStructuredOutput && len(input.ResponseFormat) > 0 {
		return nil, kernel.NewBusinessError(kernel.ReasonAgentNotSupported, "当前文本协议不支持结构化输出")
	}
	maxTokens := input.MaxOutputTokens
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	body := map[string]any{"max_tokens": maxTokens}
	systemParts := make([]string, 0, 1)
	if prompt := strings.TrimSpace(input.SystemPrompt); prompt != "" {
		systemParts = append(systemParts, prompt)
	}
	messages := make([]any, 0, len(input.Messages))
	appendToolResult := func(block map[string]any) {
		if len(messages) > 0 {
			last, _ := messages[len(messages)-1].(map[string]any)
			if last != nil && last["role"] == "user" {
				if blocks, ok := last["content"].([]any); ok {
					last["content"] = append(blocks, block)
					return
				}
			}
		}
		messages = append(messages, map[string]any{"role": "user", "content": []any{block}})
	}
	for _, message := range input.Messages {
		role := strings.ToLower(strings.TrimSpace(message.Role))
		switch role {
		case "system":
			if text := textOnlyContent(message.Content); text != "" {
				systemParts = append(systemParts, text)
			}
		case "assistant":
			if len(message.ResponseItems) > 0 {
				blocks := make([]any, 0, len(message.ResponseItems))
				for _, item := range message.ResponseItems {
					blocks = append(blocks, item)
				}
				messages = append(messages, map[string]any{"role": "assistant", "content": blocks})
				continue
			}
			blocks := make([]any, 0)
			if text := textOnlyContent(message.Content); text != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": text})
			}
			for _, call := range message.ToolCalls {
				blocks = append(blocks, map[string]any{
					"type":  "tool_use",
					"id":    call.ID,
					"name":  call.Name,
					"input": parseToolArgumentsObject(call.Arguments),
				})
			}
			if len(blocks) > 0 {
				messages = append(messages, map[string]any{"role": "assistant", "content": blocks})
			}
		case "tool":
			appendToolResult(map[string]any{
				"type":        "tool_result",
				"tool_use_id": message.ToolCallID,
				"content":     textOnlyContent(message.Content),
			})
		case "user":
			messages = append(messages, map[string]any{
				"role":    "user",
				"content": claudeContent(message.Content),
			})
		}
	}
	if len(systemParts) > 0 {
		body["system"] = strings.Join(systemParts, "\n\n")
	}
	body["messages"] = messages
	if len(input.Tools) > 0 {
		tools := make([]any, 0, len(input.Tools))
		for _, tool := range input.Tools {
			tools = append(tools, claudeToolDefinition(tool))
		}
		body["tools"] = tools
		if choice := claudeToolChoice(input.ToolChoice); choice != nil {
			body["tool_choice"] = choice
		}
	}
	return body, nil
}

// buildGeminiAgentBody 构造 Gemini generateContent 请求体，并作为唯一权威实现将连续多工具调用的
// functionResponse 轮次合并在同一条 role="user" 的 parts 数组中。
func buildGeminiAgentBody(input channelssvc.Input) (map[string]any, error) {
	systemParts := make([]any, 0)
	if prompt := strings.TrimSpace(input.SystemPrompt); prompt != "" {
		systemParts = append(systemParts, map[string]any{"text": prompt})
	}
	contents := make([]any, 0, len(input.Messages))
	for _, message := range input.Messages {
		role := strings.ToLower(strings.TrimSpace(message.Role))
		switch role {
		case "system":
			if text := textOnlyContent(message.Content); text != "" {
				systemParts = append(systemParts, map[string]any{"text": text})
			}
		case "assistant":
			parts := make([]any, 0)
			if len(message.ResponseItems) > 0 {
				for _, item := range message.ResponseItems {
					parts = append(parts, item)
				}
			} else {
				if text := textOnlyContent(message.Content); text != "" {
					parts = append(parts, map[string]any{"text": text})
				}
				for _, call := range message.ToolCalls {
					part := map[string]any{
						"functionCall": map[string]any{
							"name": call.Name,
							"args": parseToolArgumentsObject(call.Arguments),
						},
					}
					if strings.TrimSpace(call.ThoughtSignature) != "" {
						part["thoughtSignature"] = call.ThoughtSignature
					}
					parts = append(parts, part)
				}
			}
			if len(parts) > 0 {
				contents = append(contents, map[string]any{"role": "model", "parts": parts})
			}
		case "tool":
			part := map[string]any{
				"functionResponse": map[string]any{
					"name":     message.Name,
					"response": parseGeminiToolResponse(textOnlyContent(message.Content)),
				},
			}
			// Gemini 要求连续工具结果合并在同一条 role="user" 的 parts 数组中，不得拆成多条相邻 user 消息。
			if n := len(contents); n > 0 {
				if prev, ok := contents[n-1].(map[string]any); ok && prev["role"] == "user" {
					if prevParts, ok := prev["parts"].([]any); ok && len(prevParts) > 0 {
						if first, ok := prevParts[0].(map[string]any); ok {
							if _, hasFR := first["functionResponse"]; hasFR {
								prev["parts"] = append(prevParts, part)
								continue
							}
						}
					}
				}
			}
			contents = append(contents, map[string]any{
				"role":  "user",
				"parts": []any{part},
			})
		case "user":
			parts, err := agentGeminiContentParts(message.Content)
			if err != nil {
				return nil, err
			}
			if len(parts) > 0 {
				contents = append(contents, map[string]any{"role": "user", "parts": parts})
			}
		}
	}
	body := map[string]any{"contents": contents}
	if len(systemParts) > 0 {
		body["systemInstruction"] = map[string]any{"parts": systemParts}
	}
	if len(input.Tools) > 0 {
		declarations := make([]any, 0, len(input.Tools))
		for _, tool := range input.Tools {
			declarations = append(declarations, geminiToolDeclaration(tool))
		}
		body["tools"] = []any{map[string]any{"functionDeclarations": declarations}}
	}
	generationConfig := map[string]any{}
	if input.MaxOutputTokens > 0 {
		generationConfig["maxOutputTokens"] = input.MaxOutputTokens
	}
	if len(input.ResponseFormat) > 0 {
		generationConfig["responseMimeType"] = "application/json"
		generationConfig["responseJsonSchema"] = input.ResponseFormat
	}
	if len(generationConfig) > 0 {
		body["generationConfig"] = generationConfig
	}
	return body, nil
}
