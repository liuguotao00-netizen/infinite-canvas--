package agentadapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	billingsvc "mfncanvas/internal/modules/billing/service"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/agentbudget"
	"mfncanvas/internal/shared/protocol"
	"mfncanvas/internal/shared/userprincipal"
)

// directTextStepGeneration 是同步流式文本模型步依赖的 generation 窄接口，便于单元测试注入。
type directTextStepGeneration interface {
	ExecuteDirectTextStep(
		ctx context.Context,
		actor userprincipal.Actor,
		req generationdto.DirectTextStepRequest,
		onDelta func(kind, delta string),
	) (*generationdto.DirectTextStepResult, error)
}

var _ directTextStepGeneration = generationapp.Service{}

// ModelStepAdapter 对接 generationapp.ExecuteDirectTextStep 实现 Agent 同步流式 LLM Gateway 端口。
// 思考步彻底脱离异步 tasks / task_text_delta 队列，经内存 onDelta 零延迟直传增量。
type ModelStepAdapter struct {
	Generation directTextStepGeneration
}

// ExecuteTextStep 同步流式执行一次文本模型步，返回完整输出、工具调用、用量与账单投影。
func (a ModelStepAdapter) ExecuteTextStep(ctx context.Context, input agentdto.ModelStepInput, onDelta func(kind, delta string)) (agentdto.ModelStepResult, error) {
	if a.Generation == nil {
		return agentdto.ModelStepResult{ErrorCode: "model_port_unavailable", Error: "同步模型执行能力未配置"}, nil
	}
	logicalModelID := strings.TrimSpace(input.Model.LogicalModelID)
	config := copyConfigMap(input.Model.Config)
	var channelID, modelKey string
	if logicalModelID != "" {
		// 逻辑模型模式交由 ExecuteDirectTextStep 内部完成路由解析与同价备线直切，清理旧选路键避免冲突。
		stripDirectRouteKeys(config)
	} else {
		channelID = firstString(input.Model.ChannelID, stringValue(config["channelId"]))
		modelKey = firstString(input.Model.ModelKey, stringValue(config["model"]))
		if channelID == "" {
			return agentdto.ModelStepResult{ErrorCode: "model_not_configured", Error: "文本模型缺少解析后的渠道配置"}, nil
		}
		config["channelId"] = channelID
		if modelKey != "" {
			config["model"] = modelKey
		}
	}
	operation := "agent_text"
	if stringValue(input.Metadata["source"]) == "video_analysis" {
		operation = "video_analysis"
	}
	clientTaskID := fmt.Sprintf("%s-s%d-a%d", input.RunID, input.Step, input.Attempt)
	if trimmed := strings.TrimSpace(input.ClientTaskID); trimmed != "" {
		clientTaskID = trimmed
	}
	if len(clientTaskID) > 80 {
		clientTaskID = clientTaskID[:80]
	}
	maxCreditsMicro := input.MaxCreditsMicrocredits
	if maxCreditsMicro <= 0 && input.MaxCredits > 0 {
		if converted, convErr := agentbudget.CreditsToMicrocredits(input.MaxCredits); convErr == nil {
			maxCreditsMicro = converted
		}
	}
	thinkingLevel := strings.TrimSpace(input.ThinkingLevel)
	req := generationdto.DirectTextStepRequest{
		IdempotencyKey:         strings.TrimSpace(input.IdempotencyKey),
		ClientTaskID:           clientTaskID,
		ProjectID:              strings.TrimSpace(input.ProjectID),
		Operation:              operation,
		AgentTurnID:            strings.TrimSpace(input.AgentTurnID),
		MaxCreditsMicrocredits: maxCreditsMicro,
		LogicalModelID:         logicalModelID,
		ChannelID:              channelID,
		Model:                  modelKey,
		ThinkingLevel:          thinkingLevel,
		Prompt:                 lastUserText(input.Messages),
		SystemPrompt:           input.SystemPrompt,
		Messages:               directTextMessagesFromRaw(input.Messages),
		Tools:                  input.Tools,
		ToolChoice:             input.ToolChoice,
		ResponseFormat:         input.ResponseFormat,
		TextOptions:            &generationdto.DirectTextOptions{ThinkingLevel: thinkingLevel},
		BoostOutputBudget:      input.BoostOutputBudget,
		Metadata:               input.Metadata,
		Config:                 config,
	}
	directRes, err := a.Generation.ExecuteDirectTextStep(ctx, userprincipal.Actor{ID: strings.TrimSpace(input.UserID)}, req, onDelta)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			return directStepResultShell(directRes), context.Canceled
		}
		if ctx.Err() != nil {
			return directStepResultShell(directRes), ctx.Err()
		}
		code, retryable, _ := classifyAppError(err)
		errID := modelStepErrorID(ctx)
		fallback := "模型调用失败"
		if errors.Is(err, billingsvc.ErrModelPriceNotConfigured) ||
			errors.Is(err, billingsvc.ErrGroupFXNotConfigured) ||
			errors.Is(err, billingsvc.ErrPricingCatalogUnavailable) {
			fallback = "当前模型暂不可用，请联系管理员处理"
			retryable = false
		}
		message, masked := kernel.UserFacingErrorMessage(err, errID, fallback)
		if masked {
			slog.ErrorContext(ctx, "agent model step masked error",
				"error_id", errID,
				"run_id", input.RunID,
				"user_id", input.UserID,
				"channel_id", channelID,
				"model_key", modelKey,
				"logical_model_id", logicalModelID,
				"code", code,
				"err", err.Error(),
			)
		}
		shell := directStepResultShell(directRes)
		shell.ErrorCode, shell.Error, shell.Retryable = code, message, retryable
		return shell, nil
	}
	if directRes == nil {
		return agentdto.ModelStepResult{ErrorCode: "model_step_failed", Error: "同步模型步未返回结果", Retryable: true}, nil
	}
	return modelStepResultFromDirect(directRes), nil
}

func copyConfigMap(src map[string]any) map[string]any {
	out := make(map[string]any, len(src))
	for key, value := range src {
		out[key] = value
	}
	return out
}

func stripDirectRouteKeys(config map[string]any) {
	for _, key := range []string{
		"channelId", "channelModelKey", "model", "providerModelKey", "interfaceType",
		"protocolRelease", "priceRevision", "profileRevision", "priceTierId", "capabilityConfig",
	} {
		delete(config, key)
	}
}

func directStepResultShell(res *generationdto.DirectTextStepResult) agentdto.ModelStepResult {
	if res == nil {
		return agentdto.ModelStepResult{}
	}
	return agentdto.ModelStepResult{TaskID: res.BillingOrderID, TaskFacts: res.TaskFacts, Billing: res.Billing}
}

func modelStepResultFromDirect(res *generationdto.DirectTextStepResult) agentdto.ModelStepResult {
	out := agentdto.ModelStepResult{
		Text: res.Text, Reasoning: res.Reasoning, ToolCalls: bridgeToolCallsFromProtocol(res.ToolCalls),
		ResponseItems: res.ResponseItems, Usage: res.Usage, TaskID: res.BillingOrderID,
		TaskFacts: res.TaskFacts, Billing: res.Billing,
		ErrorCode: strings.TrimSpace(res.ErrorCode), Error: strings.TrimSpace(res.Error), Retryable: res.Retryable,
		InputTokens: res.InputTokens, ContextWindow: res.ContextWindow, MaxOutputTokens: res.MaxOutputTokens,
		Wire: strings.TrimSpace(res.Wire),
	}
	if out.ErrorCode != "" || out.Error != "" {
		if out.ErrorCode == "" {
			out.ErrorCode = "model_step_failed"
		}
		if directStepFactsForbidRetry(res.TaskFacts, res.Billing) {
			out.Retryable = false
		} else if agentservice.RetryableModelError(out.ErrorCode, out.Retryable, out.Error) {
			out.Retryable = true
		}
		return out
	}
	if strings.TrimSpace(out.Text) == "" && len(out.ToolCalls) == 0 {
		out.ErrorCode, out.Error, out.Retryable = "empty_output", "文本模型没有返回内容", true
	}
	return out
}

func directStepFactsForbidRetry(facts, billing map[string]any) bool {
	if billing != nil {
		status := strings.ToLower(strings.TrimSpace(fmt.Sprint(billing["status"])))
		if status == "uncertain" || status == "settled" {
			return true
		}
	}
	if len(facts) == 0 {
		return false
	}
	if submitted, ok := facts["taskSubmitted"].(bool); ok && submitted {
		return true
	}
	if canRetry, ok := facts["canRetry"].(bool); ok && !canRetry {
		return true
	}
	if outcome, ok := facts["submissionOutcome"].(string); ok {
		switch strings.ToLower(strings.TrimSpace(outcome)) {
		case "accepted", "unknown":
			return true
		}
	}
	return false
}

func bridgeToolCallsFromProtocol(calls []protocol.AgentToolCall) []agentdto.BridgeToolCall {
	if len(calls) == 0 {
		return nil
	}
	out := make([]agentdto.BridgeToolCall, 0, len(calls))
	for _, item := range calls {
		rawText := item.Arguments
		issue := strings.TrimSpace(item.ArgumentsError)
		if issue == "" {
			issue = protocol.ToolArgumentsIssue(rawText)
		}
		call := agentdto.BridgeToolCall{
			ID: strings.TrimSpace(item.ID), Name: strings.TrimSpace(item.Name),
			ArgumentsRaw: rawText, ArgumentsError: issue, ThoughtSignature: strings.TrimSpace(item.ThoughtSignature),
		}
		if issue == "" {
			if strings.TrimSpace(rawText) == "" {
				call.Arguments = json.RawMessage(`{}`)
			} else {
				call.Arguments = json.RawMessage(rawText)
			}
		}
		out = append(out, call)
	}
	return out
}

func lastUserText(messages []map[string]any) string {
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		if stringValue(message["role"]) != "user" {
			continue
		}
		switch content := message["content"].(type) {
		case string:
			if strings.TrimSpace(content) != "" {
				return content
			}
		case []any:
			var b strings.Builder
			for _, part := range content {
				if object, ok := part.(map[string]any); ok && stringValue(object["type"]) == "text" {
					b.WriteString(stringValue(object["text"]))
				}
			}
			if b.Len() > 0 {
				return b.String()
			}
		case []map[string]any:
			var b strings.Builder
			for _, object := range content {
				if stringValue(object["type"]) == "text" {
					b.WriteString(stringValue(object["text"]))
				}
			}
			if b.Len() > 0 {
				return b.String()
			}
		}
	}
	return ""
}

func classifyAppError(err error) (code string, retryable bool, message string) {
	message = sanitizeErrorMessage(err)
	var appErr *kernel.AppError
	if errors.As(err, &appErr) && appErr != nil {
		if appErr.Reason != "" {
			code = string(appErr.Reason)
		}
		if appErr.Retryable || appErr.Status == 429 || appErr.Status >= 500 ||
			appErr.Reason == kernel.ReasonStepTimeout || appErr.Reason == kernel.ReasonOutputIncomplete ||
			appErr.Reason == kernel.ReasonBadGateway || appErr.Reason == kernel.ReasonTimeout || appErr.Reason == kernel.ReasonUnavailable {
			retryable = true
		}
		if message == "" {
			message = appErr.Error()
		}
	}
	if code == "" {
		code = "model_step_error"
	}
	if message == "" {
		message = "模型调用失败"
	}
	if agentservice.RetryableModelError(code, retryable, message) {
		retryable = true
	}
	return code, retryable, message
}

func modelStepErrorID(ctx context.Context) string {
	_, requestID := generationsvc.TaskTraceIDs(ctx)
	if requestID = strings.TrimSpace(requestID); requestID != "" {
		return requestID
	}
	return "err-" + uuid.NewString()[:8]
}

func sanitizeErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	var appErr *kernel.AppError
	if errors.As(err, &appErr) && appErr != nil {
		return strings.TrimSpace(appErr.Error())
	}
	message := strings.TrimSpace(err.Error())
	if len([]rune(message)) > 300 {
		message = string([]rune(message)[:300])
	}
	return message
}

func firstString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func stringValue(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

// normalizeMessageContent 将 Go 内存直传的 []map[string]any 多模态消息分片规范化为 []any，
// 确保下游 generation 多模态检测与水合链路统一处理。
func normalizeMessageContent(raw any) any {
	typed, ok := raw.([]map[string]any)
	if !ok {
		return raw
	}
	out := make([]any, len(typed))
	for i, item := range typed {
		out[i] = item
	}
	return out
}

func directTextMessagesFromRaw(raw []map[string]any) []generationdto.DirectTextMessage {
	if len(raw) == 0 {
		return nil
	}
	out := make([]generationdto.DirectTextMessage, 0, len(raw))
	for _, item := range raw {
		if item == nil {
			continue
		}
		msg := generationdto.DirectTextMessage{
			Role:             stringValue(item["role"]),
			Content:          normalizeMessageContent(item["content"]),
			ToolCallID:       stringValue(item["toolCallId"]),
			Name:             stringValue(item["name"]),
			ReasoningContent: stringValue(item["reasoningContent"]),
		}
		if rawCalls, ok := item["toolCalls"].([]any); ok && len(rawCalls) > 0 {
			for _, rc := range rawCalls {
				callMap, ok := rc.(map[string]any)
				if !ok {
					continue
				}
				msg.ToolCalls = append(msg.ToolCalls, generationdto.DirectTextToolCall{
					ID:               stringValue(callMap["id"]),
					Name:             stringValue(callMap["name"]),
					Arguments:        callMap["arguments"],
					ThoughtSignature: stringValue(callMap["thoughtSignature"]),
				})
			}
		} else if typedCalls, ok := item["toolCalls"].([]map[string]any); ok && len(typedCalls) > 0 {
			for _, callMap := range typedCalls {
				msg.ToolCalls = append(msg.ToolCalls, generationdto.DirectTextToolCall{
					ID:               stringValue(callMap["id"]),
					Name:             stringValue(callMap["name"]),
					Arguments:        callMap["arguments"],
					ThoughtSignature: stringValue(callMap["thoughtSignature"]),
				})
			}
		}
		if rawItems, ok := item["responseItems"].([]map[string]any); ok && len(rawItems) > 0 {
			msg.ResponseItems = rawItems
		} else if anyItems, ok := item["responseItems"].([]any); ok && len(anyItems) > 0 {
			for _, ri := range anyItems {
				if m, ok := ri.(map[string]any); ok {
					msg.ResponseItems = append(msg.ResponseItems, m)
				}
			}
		}
		out = append(out, msg)
	}
	return out
}
