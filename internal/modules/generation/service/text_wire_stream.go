package service

import (
	"errors"
	channelsservice "mfncanvas/internal/modules/channels/service"

	"mfncanvas/internal/shared/protocol"
	"net/http"
	"strings"
)

// declarativeTextStreamWire 只在文本任务明确要求流式、且 create 路径是宿主已知线格式时返回线格式。
// 识别顺序与代理文本能力一致：先看本次请求路径，再看插件声明的 TextWire / create 操作。
func DeclarativeTextStreamWire(input channelsservice.Input, adapter protocol.Adapter, spec protocol.RequestSpec) string {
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
func AgentTextStreamWire(adapter protocol.AgentAdapter, spec protocol.RequestSpec) string {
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
	if path := strings.ToLower(protocol.OperationPath(meta.Agent)); strings.Contains(path, ":generatecontent") || strings.Contains(path, ":streamgeneratecontent") {
		return "gemini"
	}
	return protocol.TextWireForPath(protocol.OperationPath(meta.Agent))
}

func EnsureChatCompletionStreamUsage(payload map[string]any) error {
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

func StreamUsageOptionRejected(err error) bool {
	var httpErr ProtocolHTTPStatusError
	if !errors.As(err, &httpErr) {
		return false
	}
	if httpErr.StatusCode != http.StatusBadRequest && httpErr.StatusCode != http.StatusUnprocessableEntity {
		return false
	}
	text := strings.ToLower(httpErr.Body)
	return strings.Contains(text, "stream_options") || strings.Contains(text, "include_usage")
}

func StreamResultString(payload map[string]any, key string) string {
	if payload == nil {
		return ""
	}
	text, _ := payload[key].(string)
	return text
}
