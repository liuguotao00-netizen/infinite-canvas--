package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"gorm.io/gorm"

	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/shared/protocol"
)

// isStreamRejectedBeforeFirstByte 判断上游是否在首字节前明确拒绝流式请求（如 400/405/406/422/501 且报错指向 stream/SSE）。
// 仅在尚未吐出任何文本或思考增量时允许据此自动降级为一次非流式请求；404 模型不存在、限流/鉴权/超时/5xx 均不命中。
func isStreamRejectedBeforeFirstByte(err error) bool {
	if err == nil {
		return false
	}
	var httpErr generationsvc.ProtocolHTTPStatusError
	if errors.As(err, &httpErr) && httpErr.StatusCode == 404 {
		return false
	}
	text := strings.ToLower(err.Error())
	hasStreamHint := strings.Contains(text, "stream") ||
		strings.Contains(text, "event-stream") ||
		strings.Contains(text, "sse")
	if !hasStreamHint {
		return false
	}
	return strings.Contains(text, "400") ||
		strings.Contains(text, "405") ||
		strings.Contains(text, "406") ||
		strings.Contains(text, "422") ||
		strings.Contains(text, "501") ||
		strings.Contains(text, "bad request") ||
		strings.Contains(text, "not acceptable") ||
		strings.Contains(text, "method not allowed") ||
		strings.Contains(text, "not implemented") ||
		strings.Contains(text, "unprocessable") ||
		strings.Contains(text, "unsupported") ||
		strings.Contains(text, "not supported") ||
		strings.Contains(text, "does not support")
}

// cloneProtocolRequestSpec 深拷贝 JSON 请求体与 headers，防止流式分支原地改写 stream/stream_options/Path 污染非流式降级请求。
func cloneProtocolRequestSpec(spec protocol.RequestSpec) protocol.RequestSpec {
	cloned := spec
	if len(spec.Headers) > 0 {
		cloned.Headers = make(map[string]string, len(spec.Headers))
		for k, v := range spec.Headers {
			cloned.Headers[k] = v
		}
	}
	if spec.Body != nil {
		if raw, err := json.Marshal(spec.Body); err == nil {
			var bodyCopy map[string]any
			if err := json.Unmarshal(raw, &bodyCopy); err == nil && bodyCopy != nil {
				cloned.Body = bodyCopy
			}
		}
	}
	return cloned
}

// executeTextWireStream 执行已知线格式的声明式流式请求。Chat Completions 上游明确拒收
// stream_options 时去掉该字段重试一次；body 必须就是 spec.Body 指向的同一个对象。
func (svc Service) executeTextWireStream(store *gorm.DB, ctx context.Context, transport generationsvc.ProtocolTransportConfig, spec protocol.RequestSpec, body map[string]any, wire string, newParser func() *generationsvc.StreamingAgentParser) ([]byte, string, *generationsvc.StreamingAgentParser, error) {
	parser := newParser()
	data, mimeType, err := svc.executeProtocolBinaryRequestWithConsumer(store, ctx, transport, spec, parser.Consume)
	if err != nil && generationsvc.IsPromptCacheKeyRejected(err) {
		if _, exists := body["prompt_cache_key"]; exists {
			delete(body, "prompt_cache_key")
			parser = newParser()
			data, mimeType, err = svc.executeProtocolBinaryRequestWithConsumer(store, ctx, transport, spec, parser.Consume)
		}
	}
	if err == nil || wire != protocol.TextWireChatCompletion || !generationsvc.StreamUsageOptionRejected(err) {
		return data, mimeType, parser, err
	}
	delete(body, "stream_options")
	parser = newParser()
	data, mimeType, err = svc.executeProtocolBinaryRequestWithConsumer(store, ctx, transport, spec, parser.Consume)
	return data, mimeType, parser, err
}

// executeDeclarativeTextStream 把已知文本线的 create 请求改成 SSE。响应不是 event-stream 时返回原始 JSON，由调用方按普通创建结果解析。
func (svc Service) executeDeclarativeTextStream(store *gorm.DB, ctx context.Context, transport generationsvc.ProtocolTransportConfig, spec protocol.RequestSpec, wire string, onDelta func(string), onReasoning ...func(string)) ([]byte, *protocol.Result, error) {
	body := generationsvc.ProtocolBodyObject(spec.Body)
	if body == nil {
		return nil, nil, errors.New("声明式文本请求体必须是 JSON 对象")
	}
	if wire == "gemini" {
		spec.Path = strings.ReplaceAll(spec.Path, ":generateContent", ":streamGenerateContent")
		if !strings.Contains(spec.Path, "alt=sse") {
			if strings.Contains(spec.Path, "?") {
				spec.Path += "&alt=sse"
			} else {
				spec.Path += "?alt=sse"
			}
		}
		delete(body, "stream")
	} else {
		body["stream"] = true
		if wire == protocol.TextWireChatCompletion {
			if err := generationsvc.EnsureChatCompletionStreamUsage(body); err != nil {
				return nil, nil, err
			}
		}
	}
	spec.Body = body
	var reasoningCallback func(string)
	if len(onReasoning) > 0 {
		reasoningCallback = onReasoning[0]
	}
	data, mimeType, parser, err := svc.executeTextWireStream(store, ctx, transport, spec, body, wire, func() *generationsvc.StreamingAgentParser {
		return generationsvc.NewStreamingAgentParser(wire, onDelta, reasoningCallback)
	})
	if err != nil || !strings.Contains(strings.ToLower(mimeType), "event-stream") {
		return data, nil, err
	}
	parser.Flush()
	parsed, err := parser.Result()
	if err != nil {
		return nil, nil, err
	}
	text := generationsvc.StreamResultString(parsed, "text")
	if strings.TrimSpace(text) == "" {
		return nil, nil, errors.New("流式文本接口没有返回内容")
	}
	result := &protocol.Result{Text: text, Reasoning: generationsvc.StreamResultString(parsed, "reasoning")}
	if usage, ok := parsed["usage"].(map[string]any); ok && len(usage) > 0 {
		result.Usage = usage
	}
	return data, result, nil
}
