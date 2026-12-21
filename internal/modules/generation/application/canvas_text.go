package application

import (
	"context"
	"mfncanvas/internal/platform/kernel"
	"strings"

	"gorm.io/gorm"

	channelsvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/shared/protocol"
)

// ExecuteCanvasText 同步跑完文本。有工具或结构化输出时走声明式 Agent；其余用已经准备好的 Input。
// stream 非空且模型允许流式时，已知文本线会在生成过程中调用 OnTextDelta。
func (svc Service) ExecuteCanvasText(store *gorm.DB, ctx context.Context, row ChannelModel, input channelsvc.Input, stream *generationsvc.TaskTextStreamPublisher) (map[string]interface{}, []byte, error) {
	if strings.TrimSpace(input.Mode) == "" {
		input.Mode = "text"
	}
	ctx = svc.contextWithProtocolRegistry(ctx)
	closeStream := generationsvc.BindCanvasTextStream(&input, stream)
	defer closeStream()
	protocolID := channelsvc.AdminFirstNonEmpty(input.Config.InterfaceType, row.Protocol)
	if generationsvc.CanvasTextNeedsAgent(input) {
		agent, ok := svc.agentAdapterFor(ctx, protocolID)
		if !ok {
			return nil, nil, settingssvc.BadRequest("当前文本协议不支持工具调用")
		}
		return svc.runCanvasTextAgent(store, ctx, input, agent)
	}
	out, runErr := svc.runPreparedDeclarativeText(store, ctx, input)
	if runErr != nil {
		return nil, nil, generationsvc.CanvasTextClientError(runErr)
	}
	if err := generationsvc.RequireCanvasTextResult(out); err != nil {
		return nil, nil, err
	}
	return out, generationsvc.TextUsageBody(out), nil
}

func (svc Service) contextWithProtocolRegistry(ctx context.Context) context.Context {
	ctx = kernel.EnsureContext(ctx)
	if _, ok := channelsvc.ProtocolRegistryFromContext(ctx); ok {
		return ctx
	}
	if svc.deps.Runtime.ProtocolRegistry == nil {
		return ctx
	}
	if registry, err := svc.deps.Runtime.ProtocolRegistry(); err == nil && registry != nil {
		return channelsvc.WithProtocolRegistry(ctx, registry)
	}
	return ctx
}

func (svc Service) agentAdapterFor(ctx context.Context, protocolID string) (protocol.AgentAdapter, bool) {
	if adapter, ok := channelsvc.AgentProtocolAdapterForContext(ctx, protocolID); ok {
		return adapter, true
	}
	if svc.deps.Runtime.ProtocolRegistry == nil {
		return nil, false
	}
	registry, err := svc.deps.Runtime.ProtocolRegistry()
	if err != nil || registry == nil {
		return nil, false
	}
	adapter, ok := registry.Resolve(protocolID)
	if !ok || adapter == nil {
		return nil, false
	}
	agent, ok := adapter.(protocol.AgentAdapter)
	if !ok {
		return nil, false
	}
	if capability, ok := adapter.(protocol.AgentCapability); ok && !capability.AgentAvailable() {
		return nil, false
	}
	return agent, true
}

func (svc Service) runPreparedDeclarativeText(store *gorm.DB, ctx context.Context, input channelsvc.Input) (map[string]interface{}, error) {
	protocolID := strings.TrimSpace(input.Config.InterfaceType)
	adapter, found := channelsvc.DeclarativeProtocolAdapterForContext(ctx, protocolID)
	if !found || adapter == nil {
		if svc.deps.Runtime.ProtocolRegistry != nil {
			if registry, err := svc.deps.Runtime.ProtocolRegistry(); err == nil && registry != nil {
				adapter, found = registry.Resolve(protocolID)
			}
		}
	}
	if !found || adapter == nil {
		return nil, settingssvc.BadRequest("请求协议 " + protocolID + " 未安装")
	}
	if generationsvc.ProtocolDetachedPolling(adapter, "text") {
		return svc.SubmitDeclarativeProtocolTask(store, ctx, input, adapter)
	}
	return svc.RunDeclarativeProtocolTask(store, ctx, input, adapter)
}

func (svc Service) runCanvasTextAgent(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.AgentAdapter) (map[string]interface{}, []byte, error) {
	generationsvc.FillAgentWire(adapter, input.AgentRequests)
	request := map[string]any{
		"chatCompletion": input.AgentRequests.ChatCompletion,
		"responses":      input.AgentRequests.Responses,
		"claude":         input.AgentRequests.Claude,
		"gemini":         input.AgentRequests.Gemini,
	}
	spec, err := adapter.BuildAgent(ctx, protocol.AgentRequestContext{
		BaseURL: input.Config.BaseURL,
		Model:   input.Config.Model,
		Request: request,
	})
	if err != nil {
		return nil, nil, generationsvc.CanvasTextClientError(err)
	}
	svc.applyDeclarativeTextThinking(input, &spec)
	if input.StreamText {
		if wire := generationsvc.AgentTextStreamWire(adapter, spec); wire != "" {
			return svc.runCanvasTextAgentStream(store, ctx, input, adapter, spec, wire)
		}
	}
	raw, err := svc.executeProtocolRequest(store, ctx, generationsvc.ProtocolTransportFromInput(input), spec)
	if err != nil {
		return nil, nil, generationsvc.CanvasTextClientError(err)
	}
	return generationsvc.FinishParsedCanvasTextAgent(ctx, adapter, raw)
}

func (svc Service) runCanvasTextAgentStream(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.AgentAdapter, spec protocol.RequestSpec, wire string) (map[string]interface{}, []byte, error) {
	body := generationsvc.ProtocolBodyObject(spec.Body)
	if body == nil {
		return nil, nil, settingssvc.BadRequest("声明式文本请求体必须是 JSON 对象")
	}
	body["stream"] = true
	spec.Body = body
	if wire == protocol.TextWireChatCompletion {
		if err := generationsvc.EnsureChatCompletionStreamUsage(body); err != nil {
			return nil, nil, generationsvc.CanvasTextClientError(err)
		}
	}
	raw, mimeType, parser, err := svc.executeTextWireStream(store, ctx, generationsvc.ProtocolTransportFromInput(input), spec, body, wire, func() *generationsvc.StreamingAgentParser {
		return generationsvc.NewStreamingAgentParser(wire, input.OnTextDelta)
	})
	if err != nil {
		return nil, nil, generationsvc.CanvasTextClientError(err)
	}
	if !strings.Contains(strings.ToLower(mimeType), "event-stream") {
		return generationsvc.FinishParsedCanvasTextAgent(ctx, adapter, raw)
	}
	parser.Flush()
	parsed, err := parser.Result()
	if err != nil {
		return nil, raw, generationsvc.CanvasTextClientError(err)
	}
	text, _ := parsed["text"].(string)
	reasoning, _ := parsed["reasoning"].(string)
	calls, _ := parsed["toolCalls"].([]any)
	if calls == nil {
		calls = []any{}
	}
	if strings.TrimSpace(text) == "" && len(calls) == 0 {
		return nil, raw, settingssvc.BadRequest("文本模型没有返回内容")
	}
	out := map[string]interface{}{"mode": "text", "text": text, "toolCalls": calls}
	if strings.TrimSpace(reasoning) != "" {
		out["reasoning"] = reasoning
	}
	if usage, ok := parsed["usage"].(map[string]any); ok && len(usage) > 0 {
		out["usage"] = usage
	}
	return generationsvc.CanvasTextDeliver(out, raw)
}
