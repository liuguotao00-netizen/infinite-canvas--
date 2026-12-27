package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"mfncanvas/internal/shared/protocol"
)

func (p *StreamingAgentParser) consumeResponsesEvent(eventName string, payload map[string]any) {
	eventType := firstStreamName(eventName, streamStringField(payload, "type"))
	switch eventType {
	case "response.output_text.delta", "output_text.delta":
		p.appendText(streamStringField(payload, "delta"))
	case "response.reasoning.delta", "response.reasoning_text.delta", "response.reasoning_summary_text.delta":
		p.appendReasoning(streamStringField(payload, "delta"))
	case "response.completed", "response.incomplete":
		p.terminal = true
		response, _ := payload["response"].(map[string]any)
		if eventType == "response.incomplete" || streamStringField(response, "status") == "incomplete" {
			p.markIncomplete("responses_incomplete")
		}
		if output, ok := response["output"].([]any); ok && len(output) > 0 {
			p.replaceResponseOutputs(output)
		}
	case "response.output_item.added", "response.output_item.done":
		item, _ := payload["item"].(map[string]any)
		index := streamIntField(payload, "output_index", len(p.ensureResponseOutputs()))
		if item != nil {
			p.ensureResponseOutputs()[index] = item
			p.setResponsesToolCall(index, item)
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

func (p *StreamingAgentParser) consumeChatCompletionEvent(payload map[string]any) {
	choices, _ := payload["choices"].([]any)
	for _, value := range choices {
		choice, _ := value.(map[string]any)
		if finishReason := strings.TrimSpace(streamStringField(choice, "finish_reason")); finishReason != "" {
			p.terminal = true
			if finishReason == "length" || finishReason == "content_filter" {
				p.markIncomplete("finish_reason_" + finishReason)
			}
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

func (p *StreamingAgentParser) consumeClaudeEvent(payload map[string]any) {
	switch streamStringField(payload, "type") {
	case "content_block_start":
		block, _ := payload["content_block"].(map[string]any)
		index := streamIntField(payload, "index", len(p.toolCalls))
		if block == nil {
			return
		}
		blockType := streamStringField(block, "type")
		p.ensureClaudeBlocks()[index] = block
		switch blockType {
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
		block := p.ensureClaudeBlocks()[index]
		switch streamStringField(delta, "type") {
		case "text_delta":
			text := streamStringField(delta, "text")
			if block != nil {
				block["text"] = streamStringField(block, "text") + text
			}
			p.appendText(text)
		case "thinking_delta":
			thinking := firstRawStreamString(streamStringField(delta, "thinking"), streamStringField(delta, "text"))
			if block != nil {
				block["thinking"] = streamStringField(block, "thinking") + thinking
			}
			p.appendReasoning(thinking)
		case "signature_delta":
			if signature := streamStringField(delta, "signature"); signature != "" {
				if block == nil {
					block = map[string]any{"type": "thinking", "thinking": ""}
					p.ensureClaudeBlocks()[index] = block
				}
				block["signature"] = streamStringField(block, "signature") + signature
			}
		case "input_json_delta":
			if p.claudeToolJSON == nil {
				p.claudeToolJSON = map[int]*strings.Builder{}
			}
			if p.claudeToolJSON[index] == nil {
				p.claudeToolJSON[index] = &strings.Builder{}
				// content_block_start 可能已带完整 input 快照；收到增量后以增量重建，避免字符串拼接成非法 JSON。
				p.toolCall(index).arguments = ""
			}
			partial := streamStringField(delta, "partial_json")
			p.claudeToolJSON[index].WriteString(partial)
			p.toolCall(index).arguments += partial
		}
	case "content_block_stop":
		index := streamIntField(payload, "index", -1)
		if builder := p.claudeToolJSON[index]; builder != nil && builder.Len() > 0 {
			if block := p.claudeBlocks[index]; block != nil {
				var input any
				if err := json.Unmarshal([]byte(builder.String()), &input); err == nil {
					block["input"] = input
				}
			}
		}
	case "message_delta":
		delta, _ := payload["delta"].(map[string]any)
		if stopReason := streamStringField(delta, "stop_reason"); stopReason != "" {
			p.terminal = true
			if stopReason == "max_tokens" {
				p.markIncomplete("stop_reason_max_tokens")
			}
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

func (p *StreamingAgentParser) consumeGeminiEvent(payload map[string]any) {
	if feedback, ok := payload["promptFeedback"].(map[string]any); ok {
		if reason := streamStringField(feedback, "blockReason"); reason != "" {
			p.err = fmt.Errorf("Gemini 内容被拦截：%s", reason)
			return
		}
	}
	candidates, _ := payload["candidates"].([]any)
	for _, rawCandidate := range candidates {
		candidate, _ := rawCandidate.(map[string]any)
		if finishReason := streamStringField(candidate, "finishReason"); finishReason != "" {
			p.terminal = true
			switch finishReason {
			case "MAX_TOKENS", "SAFETY", "RECITATION", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII", "OTHER":
				p.markIncomplete("gemini_finish_" + finishReason)
			}
		}
		content, _ := candidate["content"].(map[string]any)
		parts, _ := content["parts"].([]any)
		for _, rawPart := range parts {
			part, _ := rawPart.(map[string]any)
			if part == nil {
				continue
			}
			p.appendResponseItem(part)
			thought, _ := part["thought"].(bool)
			if text := streamStringField(part, "text"); text != "" {
				if thought {
					p.appendReasoning(text)
				} else {
					p.appendText(text)
				}
			}
			functionCall, _ := part["functionCall"].(map[string]any)
			if functionCall != nil {
				index := len(p.toolCalls)
				call := p.toolCall(index)
				call.name = streamStringField(functionCall, "name")
				argsJSON := ""
				if args := functionCall["args"]; args != nil {
					if encoded, err := json.Marshal(args); err == nil {
						argsJSON = string(encoded)
					}
				}
				call.arguments = argsJSON
				call.thoughtSignature = firstRawStreamString(streamStringField(part, "thoughtSignature"), streamStringField(part, "thought_signature"))
				// 优先保留上游返回的原生 functionCall.id；仅为空时按调用内容 + 批内序号生成稳定合成 ID。
				if nativeID := strings.TrimSpace(streamStringField(functionCall, "id")); nativeID != "" {
					call.id = nativeID
				} else {
					call.id = syntheticStreamingToolCallID(call.name, argsJSON, call.thoughtSignature, index)
				}
			}
		}
	}
}

func (p *StreamingAgentParser) toolCall(index int) *streamingToolCall {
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

func (p *StreamingAgentParser) setToolCall(index int, id, name, arguments string) {
	call := p.toolCall(index)
	call.id = id
	call.name = name
	call.arguments = arguments
}

func (p *StreamingAgentParser) responseToolCallIndex(payload map[string]any) int {
	itemID := strings.TrimSpace(streamStringField(payload, "item_id"))
	callID := strings.TrimSpace(streamStringField(payload, "call_id"))
	for _, key := range []string{itemID, callID} {
		if key == "" {
			continue
		}
		if index, ok := p.responseCallIDs[key]; ok {
			return index
		}
		for index, call := range p.toolCalls {
			if call != nil && call.id == key {
				return index
			}
		}
	}
	return streamIntField(payload, "output_index", len(p.toolCalls))
}

func (p *StreamingAgentParser) registerResponseCallID(id string, index int) {
	if strings.TrimSpace(id) == "" {
		return
	}
	if p.responseCallIDs == nil {
		p.responseCallIDs = map[string]int{}
	}
	p.responseCallIDs[id] = index
}

// setResponsesToolCall 只消费原生 function_call 输出项；item_id/call_id 分别登记用于匹配增量事件，
// 最终 item 的 arguments 作为权威值覆盖增量累积，避免缺失增量时把坏参数当作合法空对象。
func (p *StreamingAgentParser) setResponsesToolCall(index int, item map[string]any) {
	if item == nil || streamStringField(item, "type") != "function_call" {
		return
	}
	call := p.toolCall(index)
	callID := strings.TrimSpace(streamStringField(item, "call_id"))
	itemID := strings.TrimSpace(streamStringField(item, "id"))
	if callID != "" {
		call.id = callID
	} else if call.id == "" && itemID != "" {
		call.id = itemID
	}
	p.registerResponseCallID(itemID, index)
	p.registerResponseCallID(callID, index)
	if name := streamStringField(item, "name"); name != "" {
		call.name = name
	}
	if raw, exists := item["arguments"]; exists && raw != nil {
		if text, ok := raw.(string); ok {
			call.arguments = text
		} else if encoded, err := json.Marshal(raw); err == nil {
			call.arguments = string(encoded)
		}
	}
}

func (p *StreamingAgentParser) ensureResponseOutputs() map[int]map[string]any {
	if p.responseOutputs == nil {
		p.responseOutputs = map[int]map[string]any{}
	}
	return p.responseOutputs
}

func (p *StreamingAgentParser) replaceResponseOutputs(output []any) {
	p.responseOutputs = map[int]map[string]any{}
	p.responseCallIDs = map[string]int{}
	for index, raw := range output {
		if item, ok := raw.(map[string]any); ok && item != nil {
			p.responseOutputs[index] = item
			p.setResponsesToolCall(index, item)
		}
	}
}

func (p *StreamingAgentParser) appendResponseItem(item map[string]any) {
	if item == nil {
		return
	}
	p.responseItems = append(p.responseItems, item)
}

func (p *StreamingAgentParser) ensureClaudeBlocks() map[int]map[string]any {
	if p.claudeBlocks == nil {
		p.claudeBlocks = map[int]map[string]any{}
	}
	return p.claudeBlocks
}

func (p *StreamingAgentParser) responseItemList() []map[string]any {
	if p.protocol == protocol.TextWireClaude {
		indices := make([]int, 0, len(p.claudeBlocks))
		for index := range p.claudeBlocks {
			indices = append(indices, index)
		}
		sort.Ints(indices)
		items := make([]map[string]any, 0, len(indices))
		for _, index := range indices {
			if block := p.claudeBlocks[index]; block != nil {
				items = append(items, block)
			}
		}
		if len(items) > 0 {
			return items
		}
	}
	if len(p.responseOutputs) > 0 {
		indices := make([]int, 0, len(p.responseOutputs))
		for index := range p.responseOutputs {
			indices = append(indices, index)
		}
		sort.Ints(indices)
		items := make([]map[string]any, 0, len(indices))
		for _, index := range indices {
			if item := p.responseOutputs[index]; item != nil {
				items = append(items, item)
			}
		}
		if len(items) > 0 {
			return items
		}
	}
	return p.responseItems
}
