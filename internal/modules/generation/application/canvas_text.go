package application

import (
	"context"
	"mfncanvas/internal/platform/kernel"
	"strings"
	"sync/atomic"

	"gorm.io/gorm"

	channelsvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/shared/protocol"
)

// ExecuteCanvasText 同步跑完文本。有工具或结构化输出时走声明式 Agent；其余用已经准备好的 Input。
// stream 非空且模型允许流式时，已知文本线会在生成过程中调用 OnTextDelta。
func (svc Service) ExecuteCanvasText(store *gorm.DB, ctx context.Context, row ChannelModel, input channelsvc.Input, stream *generationsvc.TaskTextStreamPublisher) (map[string]interface{}, []byte, error) {
	closeStream := generationsvc.BindCanvasTextStream(&input, stream)
	defer closeStream()
	return svc.executePreparedCanvasText(store, ctx, row, input)
}

// executePreparedCanvasText 执行已准备流式回调的文本请求（画布异步文本与 Agent 同步直连步共用唯一执行入口）。
func (svc Service) executePreparedCanvasText(store *gorm.DB, ctx context.Context, row ChannelModel, input channelsvc.Input) (map[string]interface{}, []byte, error) {
	if strings.TrimSpace(input.Mode) == "" {
		input.Mode = "text"
	}
	ctx = svc.contextWithProtocolRegistry(ctx)
	protocolID := channelsvc.AdminFirstNonEmpty(input.Config.InterfaceType, row.Protocol)
	if generationsvc.CanvasTextNeedsAgent(input) {
		agent, ok := svc.agentAdapterFor(ctx, protocolID)
		if !ok {
			return nil, nil, kernel.NewBusinessError(kernel.ReasonAgentNotSupported, "当前文本协议不支持工具调用")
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
		return nil, kernel.BadRequest("请求协议 " + protocolID + " 未安装")
	}
	if generationsvc.ProtocolDetachedPolling(adapter, "text") {
		return svc.SubmitDeclarativeProtocolTask(store, ctx, input, adapter)
	}
	return svc.RunDeclarativeProtocolTask(store, ctx, input, adapter)
}

func (svc Service) runCanvasTextAgent(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.AgentAdapter) (map[string]interface{}, []byte, error) {
	ctx = withAdapterProtocolAnalytics(ctx, adapter)
	wire := generationsvc.AgentWireForAdapter(adapter)
	request, buildErr := generationsvc.BuildAgentRequest(input, wire)
	if buildErr != nil {
		return nil, nil, generationsvc.CanvasTextClientError(buildErr)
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
	sendCtx := generationsvc.WithProviderRequestKind(ctx, requestKindCreate)
	if input.StreamText {
		if streamWire := generationsvc.AgentTextStreamWire(adapter, spec); streamWire != "" {
			var emittedAny atomic.Bool
			streamInput := input
			if origText := input.OnTextDelta; origText != nil {
				streamInput.OnTextDelta = func(delta string) {
					if delta != "" {
						emittedAny.Store(true)
					}
					origText(delta)
				}
			} else {
				streamInput.OnTextDelta = func(delta string) {
					if delta != "" {
						emittedAny.Store(true)
					}
				}
			}
			if origReasoning := input.OnReasoningDelta; origReasoning != nil {
				streamInput.OnReasoningDelta = func(delta string) {
					if delta != "" {
						emittedAny.Store(true)
					}
					origReasoning(delta)
				}
			} else {
				streamInput.OnReasoningDelta = func(delta string) {
					if delta != "" {
						emittedAny.Store(true)
					}
				}
			}
			out, raw, streamErr := svc.runCanvasTextAgentStream(store, sendCtx, streamInput, adapter, cloneProtocolRequestSpec(spec), streamWire)
			if streamErr == nil {
				return out, raw, nil
			}
			// 仅在首字节（任何增量）尚未发出且上游明确拒流时自动降级为非流式；已吐字后绝不重跑。
			if emittedAny.Load() || !isStreamRejectedBeforeFirstByte(streamErr) {
				return nil, raw, streamErr
			}
		}
	}
	raw, err := svc.executeProtocolRequest(store, sendCtx, generationsvc.ProtocolTransportFromInput(input), spec)
	activeSpec := spec
	if err != nil && strings.TrimSpace(input.PromptCacheKey) != "" && generationsvc.IsPromptCacheKeyRejected(err) {
		input.PromptCacheKey = ""
		if retryRequest, retryErr := generationsvc.BuildAgentRequest(input, wire); retryErr == nil {
			if retrySpec, specErr := adapter.BuildAgent(sendCtx, protocol.AgentRequestContext{
				BaseURL: input.Config.BaseURL,
				Model:   input.Config.Model,
				Request: retryRequest,
			}); specErr == nil {
				svc.applyDeclarativeTextThinking(input, &retrySpec)
				raw, err = svc.executeProtocolRequest(store, sendCtx, generationsvc.ProtocolTransportFromInput(input), retrySpec)
				activeSpec = retrySpec
			}
		}
	}
	if err != nil {
		return nil, nil, generationsvc.CanvasTextClientError(err)
	}
	out, raw, parseErr := generationsvc.FinishParsedCanvasTextAgent(ctx, adapter, raw)
	if parseErr != nil {
		return nil, raw, parseErr
	}
	attachTextExecutionFacts(out, wire, input, generationsvc.ProtocolBodyObject(activeSpec.Body))
	return out, raw, nil
}

func attachTextExecutionFacts(out map[string]interface{}, wire string, input channelsvc.Input, finalBody map[string]any) {
	if out == nil {
		return
	}
	usage, _ := out["usage"].(map[string]any)
	out["execution"] = generationsvc.BuildTextExecutionFacts(wire, input, finalBody, usage)
}

func (svc Service) runCanvasTextAgentStream(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.AgentAdapter, spec protocol.RequestSpec, wire string) (map[string]interface{}, []byte, error) {
	body := generationsvc.ProtocolBodyObject(spec.Body)
	if body == nil {
		return nil, nil, kernel.BadRequest("声明式文本请求体必须是 JSON 对象")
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
				return nil, nil, generationsvc.CanvasTextClientError(err)
			}
		}
	}
	spec.Body = body
	raw, mimeType, parser, err := svc.executeTextWireStream(store, ctx, generationsvc.ProtocolTransportFromInput(input), spec, body, wire, func() *generationsvc.StreamingAgentParser {
		return generationsvc.NewStreamingAgentParser(wire, input.OnTextDelta, input.OnReasoningDelta)
	})
	if err != nil {
		return nil, nil, generationsvc.CanvasTextClientError(err)
	}
	if !strings.Contains(strings.ToLower(mimeType), "event-stream") {
		out, raw, parseErr := generationsvc.FinishParsedCanvasTextAgent(ctx, adapter, raw)
		if parseErr != nil {
			return nil, raw, parseErr
		}
		attachTextExecutionFacts(out, wire, input, generationsvc.ProtocolBodyObject(spec.Body))
		return out, raw, nil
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
		return nil, raw, kernel.BadRequest("文本模型没有返回内容")
	}
	out := map[string]interface{}{"mode": "text", "text": text, "toolCalls": calls}
	if strings.TrimSpace(reasoning) != "" {
		out["reasoning"] = reasoning
	}
	if usage, ok := parsed["usage"].(map[string]any); ok && len(usage) > 0 {
		out["usage"] = usage
	}
	if items, ok := parsed["responseItems"].([]map[string]any); ok && len(items) > 0 {
		out["responseItems"] = items
	} else if items, ok := parsed["responseItems"].([]any); ok && len(items) > 0 {
		out["responseItems"] = items
	}
	delivered, usageBody, deliverErr := generationsvc.CanvasTextDeliver(out, raw)
	if deliverErr != nil {
		return nil, raw, deliverErr
	}
	attachTextExecutionFacts(delivered, wire, input, generationsvc.ProtocolBodyObject(spec.Body))
	return delivered, usageBody, nil
}
