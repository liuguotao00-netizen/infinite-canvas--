package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
)

func runHandwrittenTextTask(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
	switch strings.TrimSpace(input.Config.InterfaceType) {
	case string(model.ChannelInterfaceChatCompletion):
		return runChatCompletionsTextTask(ctx, input)
	case string(model.ChannelInterfaceOpenAIResponse):
		return runResponsesTextTask(ctx, input)
	case string(model.ChannelInterfaceClaudeAPI):
		return runClaudeTextTask(ctx, input)
	default:
		return runLegacyTextTask(ctx, input)
	}
}

func runLegacyTextTask(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
	responseInput, err := handwrittenTextResponseInput(input)
	if err != nil {
		return nil, err
	}
	body := map[string]interface{}{"model": input.Config.Model, "input": responseInput}
	generation.ApplyTextThinking(body, input, "responses")
	applyTextOutputLimit(body, handwrittenMaxOutputTokens(input), "max_output_tokens")
	result, err := requestHandwrittenTextProvider(ctx, input, "/responses", body, protocol.TextWireResponses)
	if err != nil {
		if !shouldFallbackTextToChat(err) {
			return nil, err
		}
		result, chatErr := runChatCompletionsTextTask(ctx, input)
		if chatErr == nil {
			return result, nil
		}
		return nil, fmt.Errorf("文本接口请求失败：Responses API %v；Chat Completions %v", err, chatErr)
	}
	return result, nil
}

func runResponsesTextTask(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
	responseInput, err := handwrittenTextResponseInput(input)
	if err != nil {
		return nil, err
	}
	body := map[string]interface{}{"model": input.Config.Model, "input": responseInput}
	generation.ApplyTextThinking(body, input, "responses")
	applyTextOutputLimit(body, handwrittenMaxOutputTokens(input), "max_output_tokens")
	return requestHandwrittenTextProvider(ctx, input, "/responses", body, protocol.TextWireResponses)
}

func runChatCompletionsTextTask(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
	messages := []map[string]interface{}{}
	if systemPrompt := strings.TrimSpace(input.Config.SystemPrompt); systemPrompt != "" {
		messages = append(messages, map[string]interface{}{"role": "system", "content": systemPrompt})
	}
	messages = append(messages, validatedHandwrittenTextHistory(input.TextHistory)...)
	userContent, err := handwrittenTextChatContent(input)
	if err != nil {
		return nil, err
	}
	messages = append(messages, map[string]interface{}{"role": "user", "content": userContent})
	body := map[string]interface{}{"model": input.Config.Model, "messages": messages}
	generation.ApplyTextThinking(body, input, "chat-completion")
	applyTextOutputLimit(body, handwrittenMaxOutputTokens(input), "max_tokens")
	return requestHandwrittenTextProvider(ctx, input, "/chat/completions", body, protocol.TextWireChatCompletion)
}

func runClaudeTextTask(ctx context.Context, input generation.Input) (map[string]interface{}, error) {
	if len(input.ReferenceVideos) > 0 {
		return nil, errors.New("Claude API 当前不支持视频参考输入")
	}
	messages := make([]map[string]interface{}, 0, len(input.TextHistory)+1)
	messages = append(messages, validatedHandwrittenTextHistory(input.TextHistory)...)
	content, err := handwrittenClaudeTextContent(input)
	if err != nil {
		return nil, err
	}
	messages = append(messages, map[string]interface{}{"role": "user", "content": content})
	maxTokens := handwrittenMaxOutputTokens(input)
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	body := map[string]interface{}{"model": input.Config.Model, "max_tokens": maxTokens, "messages": messages}
	generation.ApplyTextThinking(body, input, "claude-api")
	if systemPrompt := strings.TrimSpace(input.Config.SystemPrompt); systemPrompt != "" {
		body["system"] = systemPrompt
	}
	return requestHandwrittenTextProvider(ctx, input, "/messages", body, protocol.TextWireClaude)
}

func requestHandwrittenTextProvider(ctx context.Context, input generation.Input, path string, body map[string]interface{}, wire string) (map[string]interface{}, error) {
	if input.StreamText {
		body["stream"] = true
		if wire == protocol.TextWireChatCompletion {
			if err := ensureChatCompletionStreamUsage(body); err != nil {
				return nil, err
			}
		}
		spec := protocol.RequestSpec{Method: http.MethodPost, Path: path, Body: body}
		if wire == protocol.TextWireClaude {
			spec.Auth = protocol.ManifestAuth{Type: "anthropic"}
		}
		data, mimeType, parser, err := executeTextWireStream(ctx, protocolTransportFromInput(input), spec, body, wire, func() *streamingAgentParser {
			return newStreamingAgentParser(wire, input.OnTextDelta)
		})
		if err != nil {
			return nil, err
		}
		if strings.Contains(strings.ToLower(mimeType), "event-stream") && parser != nil {
			parser.flush()
			parsed, parseErr := parser.result()
			if parseErr != nil {
				return nil, parseErr
			}
			text := stringField(parsed, "text")
			if strings.TrimSpace(text) == "" {
				return nil, errors.New("流式文本接口没有返回内容")
			}
			out := providerTextTaskResult(providerTextResult{Text: text, Reasoning: stringField(parsed, "reasoning")})
			if usage, ok := parsed["usage"].(map[string]any); ok && len(usage) > 0 {
				out["usage"] = usage
			}
			return out, nil
		}
		var payload map[string]interface{}
		if err := json.Unmarshal(data, &payload); err != nil {
			return nil, errors.New("文本接口没有返回内容")
		}
		return finishHandwrittenTextPayload(payload, wire)
	}
	var payload map[string]interface{}
	if err := postJSON(ctx, input.Config, path, body, &payload); err != nil {
		return nil, err
	}
	return finishHandwrittenTextPayload(payload, wire)
}

func finishHandwrittenTextPayload(payload map[string]interface{}, wire string) (map[string]interface{}, error) {
	text, reasoning, err := extractHandwrittenTextResult(payload, wire)
	if err != nil {
		return nil, err
	}
	out := providerTextTaskResult(providerTextResult{Text: text, Reasoning: reasoning})
	if usage, ok := payload["usage"].(map[string]interface{}); ok && len(usage) > 0 {
		out["usage"] = usage
	}
	return out, nil
}

type providerTextResult struct {
	Text      string
	Reasoning string
}

func providerTextTaskResult(result providerTextResult) map[string]interface{} {
	payload := map[string]interface{}{"mode": "text", "text": result.Text}
	if strings.TrimSpace(result.Reasoning) != "" {
		payload["reasoning"] = result.Reasoning
	}
	return payload
}

func applyTextOutputLimit(body map[string]interface{}, limit int, field string) {
	if limit > 0 {
		body[field] = limit
	}
}

func handwrittenMaxOutputTokens(input generation.Input) int {
	return input.MaxOutputTokens
}

func handwrittenClaudeTextContent(input generation.Input) (interface{}, error) {
	if len(input.ReferenceVideos) > 0 {
		return nil, errors.New("Claude 文本接口不支持参考视频，请换用支持视频识别的文本模型")
	}
	if len(input.ReferenceImages) == 0 {
		return input.Prompt, nil
	}
	content := []map[string]interface{}{{"type": "text", "text": input.Prompt}}
	for _, image := range input.ReferenceImages {
		value, err := openAIImageInputURL(image)
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(value, "data:") {
			mimeType, data, ok := splitDataURL(value)
			if !ok {
				return nil, errors.New("Claude 参考图片 data URL 无效")
			}
			content = append(content, map[string]interface{}{"type": "image", "source": map[string]interface{}{"type": "base64", "media_type": mimeType, "data": data}})
		} else {
			content = append(content, map[string]interface{}{"type": "image", "source": map[string]interface{}{"type": "url", "url": value}})
		}
	}
	return content, nil
}

func splitDataURL(value string) (string, string, bool) {
	if !strings.HasPrefix(value, "data:") {
		return "", "", false
	}
	separator := strings.Index(value, ",")
	if separator <= len("data:") {
		return "", "", false
	}
	header := strings.TrimPrefix(value[:separator], "data:")
	if !strings.HasSuffix(header, ";base64") {
		return "", "", false
	}
	return strings.TrimSuffix(header, ";base64"), value[separator+1:], value[separator+1:] != ""
}

func handwrittenTextResponseInput(input generation.Input) (interface{}, error) {
	systemPrompt := strings.TrimSpace(input.Config.SystemPrompt)
	if len(input.TextHistory) == 0 && len(input.ReferenceImages) == 0 && len(input.ReferenceVideos) == 0 {
		return withSystemPrompt(input.Config, input.Prompt), nil
	}
	messages := make([]map[string]interface{}, 0, len(input.TextHistory)+2)
	if systemPrompt != "" {
		messages = append(messages, map[string]interface{}{"role": "system", "content": systemPrompt})
	}
	messages = append(messages, validatedHandwrittenTextHistory(input.TextHistory)...)
	content, err := handwrittenTextResponseContent(input)
	if err != nil {
		return nil, err
	}
	messages = append(messages, map[string]interface{}{"role": "user", "content": content})
	return messages, nil
}

func validatedHandwrittenTextHistory(history []generation.TextMessage) []map[string]interface{} {
	result := make([]map[string]interface{}, 0, len(history))
	for _, message := range history {
		role := strings.ToLower(strings.TrimSpace(message.Role))
		content := strings.TrimSpace(fmt.Sprint(message.Content))
		if content == "<nil>" {
			content = ""
		}
		if (role != "user" && role != "assistant") || content == "" {
			continue
		}
		result = append(result, map[string]interface{}{"role": role, "content": content})
	}
	return result
}

func handwrittenTextResponseContent(input generation.Input) ([]map[string]interface{}, error) {
	content := []map[string]interface{}{{"type": "input_text", "text": input.Prompt}}
	for _, image := range input.ReferenceImages {
		url, err := openAIImageInputURL(image)
		if err != nil {
			return nil, err
		}
		content = append(content, map[string]interface{}{"type": "input_image", "image_url": url})
	}
	for _, video := range input.ReferenceVideos {
		url, err := openAIVideoInputURL(video)
		if err != nil {
			return nil, err
		}
		content = append(content, map[string]interface{}{"type": "input_video", "video_url": url})
	}
	return content, nil
}

func handwrittenTextChatContent(input generation.Input) (interface{}, error) {
	if len(input.ReferenceImages) == 0 && len(input.ReferenceVideos) == 0 {
		return input.Prompt, nil
	}
	content := []map[string]interface{}{{"type": "text", "text": input.Prompt}}
	for _, image := range input.ReferenceImages {
		url, err := openAIImageInputURL(image)
		if err != nil {
			return nil, err
		}
		content = append(content, map[string]interface{}{"type": "image_url", "image_url": map[string]interface{}{"url": url}})
	}
	for _, video := range input.ReferenceVideos {
		url, err := openAIVideoInputURL(video)
		if err != nil {
			return nil, err
		}
		content = append(content, map[string]interface{}{"type": "video_url", "video_url": map[string]interface{}{"url": url}})
	}
	return content, nil
}

func openAIVideoInputURL(media generation.Media) (string, error) {
	value := strings.TrimSpace(media.DataURL)
	if strings.HasPrefix(value, "data:video/") {
		return value, nil
	}
	if strings.HasPrefix(value, "data:") {
		return "", errors.New("参考视频 MIME 类型无效，请重新读取或上传视频")
	}
	value = strings.TrimSpace(media.URL)
	if strings.HasPrefix(value, "data:video/") || isPublicMediaURL(value) {
		return value, nil
	}
	if strings.HasPrefix(value, "data:") {
		return "", errors.New("参考视频 MIME 类型无效，请重新读取或上传视频")
	}
	return "", errors.New("文本多模态参考视频需要公网 URL 或 base64 data URL")
}

func shouldFallbackTextToChat(err error) bool {
	status := 0
	var httpErr providerHTTPError
	var protocolErr protocolHTTPStatusError
	switch {
	case errors.As(err, &httpErr):
		status = httpErr.StatusCode
	case errors.As(err, &protocolErr):
		status = protocolErr.StatusCode
	default:
		return false
	}
	switch status {
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return true
	default:
		return false
	}
}

func extractHandwrittenTextResult(payload map[string]interface{}, wire string) (string, string, error) {
	if payload == nil {
		return "", "", errors.New("文本接口没有返回内容")
	}
	switch wire {
	case protocol.TextWireChatCompletion:
		choices, _ := payload["choices"].([]interface{})
		if len(choices) == 0 {
			return "", "", errors.New("文本接口没有返回内容")
		}
		choice, _ := choices[0].(map[string]interface{})
		message, _ := choice["message"].(map[string]interface{})
		text := strings.TrimSpace(fmt.Sprint(message["content"]))
		if text == "<nil>" {
			text = ""
		}
		if text == "" {
			return "", "", errors.New("文本接口没有返回内容")
		}
		return text, "", nil
	case protocol.TextWireClaude:
		content, _ := payload["content"].([]interface{})
		var textBuilder strings.Builder
		for _, item := range content {
			block, _ := item.(map[string]interface{})
			if stringField(block, "type") == "text" {
				textBuilder.WriteString(stringField(block, "text"))
			}
		}
		text := strings.TrimSpace(textBuilder.String())
		if text == "" {
			return "", "", errors.New("文本接口没有返回内容")
		}
		return text, "", nil
	default:
		if text := strings.TrimSpace(stringField(payload, "output_text")); text != "" {
			return text, "", nil
		}
		if output, ok := payload["output"].([]interface{}); ok {
			var textBuilder strings.Builder
			var reasoning string
			for _, item := range output {
				block, _ := item.(map[string]interface{})
				for _, partValue := range asInterfaceSlice(block["content"]) {
					part, _ := partValue.(map[string]interface{})
					switch stringField(part, "type") {
					case "output_text", "text":
						textBuilder.WriteString(stringField(part, "text"))
					case "reasoning", "summary_text":
						reasoning = firstNonEmpty(reasoning, stringField(part, "text"))
					}
				}
			}
			text := strings.TrimSpace(textBuilder.String())
			if text != "" {
				return text, reasoning, nil
			}
		}
		return "", "", errors.New("文本接口没有返回内容")
	}
}

func asInterfaceSlice(value interface{}) []interface{} {
	switch typed := value.(type) {
	case []interface{}:
		return typed
	default:
		return nil
	}
}
