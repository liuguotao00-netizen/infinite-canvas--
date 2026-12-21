package application

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/shared/protocol"
)

// executeTextWireStream 执行已知线格式的声明式流式请求。Chat Completions 上游明确拒收
// stream_options 时去掉该字段重试一次；body 必须就是 spec.Body 指向的同一个对象。
func (svc Service) executeTextWireStream(store *gorm.DB, ctx context.Context, transport generationsvc.ProtocolTransportConfig, spec protocol.RequestSpec, body map[string]any, wire string, newParser func() *generationsvc.StreamingAgentParser) ([]byte, string, *generationsvc.StreamingAgentParser, error) {
	parser := newParser()
	data, mimeType, err := svc.executeProtocolBinaryRequestWithConsumer(store, ctx, transport, spec, parser.Consume)
	if err == nil || wire != protocol.TextWireChatCompletion || !generationsvc.StreamUsageOptionRejected(err) {
		return data, mimeType, parser, err
	}
	delete(body, "stream_options")
	parser = newParser()
	data, mimeType, err = svc.executeProtocolBinaryRequestWithConsumer(store, ctx, transport, spec, parser.Consume)
	return data, mimeType, parser, err
}

// executeDeclarativeTextStream 把已知文本线的 create 请求改成 SSE。响应不是 event-stream 时返回原始 JSON，由调用方按普通创建结果解析。
func (svc Service) executeDeclarativeTextStream(store *gorm.DB, ctx context.Context, transport generationsvc.ProtocolTransportConfig, spec protocol.RequestSpec, wire string, onDelta func(string)) ([]byte, *protocol.Result, error) {
	body := generationsvc.ProtocolBodyObject(spec.Body)
	if body == nil {
		return nil, nil, errors.New("声明式文本请求体必须是 JSON 对象")
	}
	body["stream"] = true
	spec.Body = body
	if wire == protocol.TextWireChatCompletion {
		if err := generationsvc.EnsureChatCompletionStreamUsage(body); err != nil {
			return nil, nil, err
		}
	}
	data, mimeType, parser, err := svc.executeTextWireStream(store, ctx, transport, spec, body, wire, func() *generationsvc.StreamingAgentParser {
		return generationsvc.NewStreamingAgentParser(wire, onDelta)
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
