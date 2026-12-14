package service

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/protocol"
)

// declarativeTextStreamWire 只在文本任务明确要求流式、且 create 路径是宿主已知线格式时返回线格式。
// 识别顺序与代理文本能力一致：先看本次请求路径，再看插件声明的 TextWire / create 操作。
func declarativeTextStreamWire(input generation.Input, adapter protocol.Adapter, spec protocol.RequestSpec) string {
	if !strings.EqualFold(strings.TrimSpace(input.Mode), "text") || !input.StreamText {
		return ""
	}
	if wire := protocol.TextWireForPath(spec.Path); wire != "" {
		return wire
	}
	if adapter == nil {
		return ""
	}
	meta := adapter.Metadata()
	if wire := strings.TrimSpace(meta.TextWire); wire != "" {
		return wire
	}
	if wire := protocol.TextWireForOperation(meta.Create); wire != "" {
		return wire
	}
	return protocol.TextWireForPath(protocol.OperationPath(meta.Create))
}

// agentTextStreamWire 识别 Agent 请求是否走宿主已知文本线，识别不出时保持整包 JSON。
func agentTextStreamWire(adapter protocol.AgentAdapter, spec protocol.RequestSpec) string {
	if wire := protocol.TextWireForPath(spec.Path); wire != "" {
		return wire
	}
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
	return protocol.TextWireForPath(protocol.OperationPath(meta.Agent))
}

func ensureChatCompletionStreamUsage(payload map[string]any) error {
	options := map[string]any{}
	if value, exists := payload["stream_options"]; exists {
		var ok bool
		options, ok = value.(map[string]any)
		if !ok {
			return errors.New("stream_options 必须是 JSON 对象")
		}
	}
	options["include_usage"] = true
	payload["stream_options"] = options
	return nil
}

func streamUsageOptionRejected(err error) bool {
	var httpErr protocolHTTPStatusError
	if !errors.As(err, &httpErr) {
		return false
	}
	if httpErr.StatusCode != http.StatusBadRequest && httpErr.StatusCode != http.StatusUnprocessableEntity {
		return false
	}
	text := strings.ToLower(httpErr.Body)
	return strings.Contains(text, "stream_options") || strings.Contains(text, "include_usage")
}

// executeTextWireStream 执行已知线格式的声明式流式请求。Chat Completions 上游明确拒收
// stream_options 时去掉该字段重试一次；body 必须就是 spec.Body 指向的同一个对象。
func executeTextWireStream(ctx context.Context, transport protocolTransportConfig, spec protocol.RequestSpec, body map[string]any, wire string, newParser func() *streamingAgentParser) ([]byte, string, *streamingAgentParser, error) {
	parser := newParser()
	data, mimeType, err := executeProtocolBinaryRequestWithConsumer(ctx, transport, spec, parser.consume)
	if err == nil || wire != protocol.TextWireChatCompletion || !streamUsageOptionRejected(err) {
		return data, mimeType, parser, err
	}
	delete(body, "stream_options")
	parser = newParser()
	data, mimeType, err = executeProtocolBinaryRequestWithConsumer(ctx, transport, spec, parser.consume)
	return data, mimeType, parser, err
}

// executeDeclarativeTextStream 把已知文本线的 create 请求改成 SSE。响应不是 event-stream 时返回原始 JSON，由调用方按普通创建结果解析。
func executeDeclarativeTextStream(ctx context.Context, transport protocolTransportConfig, spec protocol.RequestSpec, wire string, onDelta func(string)) ([]byte, *protocol.Result, error) {
	body := protocolBodyObject(spec.Body)
	if body == nil {
		return nil, nil, errors.New("声明式文本请求体必须是 JSON 对象")
	}
	body["stream"] = true
	spec.Body = body
	if wire == protocol.TextWireChatCompletion {
		if err := ensureChatCompletionStreamUsage(body); err != nil {
			return nil, nil, err
		}
	}
	data, mimeType, parser, err := executeTextWireStream(ctx, transport, spec, body, wire, func() *streamingAgentParser {
		return newStreamingAgentParser(wire, onDelta)
	})
	if err != nil || !strings.Contains(strings.ToLower(mimeType), "event-stream") {
		return data, nil, err
	}
	parser.flush()
	parsed, err := parser.result()
	if err != nil {
		return nil, nil, err
	}
	text := streamResultString(parsed, "text")
	if strings.TrimSpace(text) == "" {
		return nil, nil, errors.New("流式文本接口没有返回内容")
	}
	result := &protocol.Result{Text: text, Reasoning: streamResultString(parsed, "reasoning")}
	if usage, ok := parsed["usage"].(map[string]any); ok && len(usage) > 0 {
		result.Usage = usage
	}
	return data, result, nil
}

func streamResultString(payload map[string]any, key string) string {
	if payload == nil {
		return ""
	}
	text, _ := payload[key].(string)
	return text
}
