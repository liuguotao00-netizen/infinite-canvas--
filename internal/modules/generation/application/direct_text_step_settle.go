package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logssvc "mfncanvas/internal/modules/logs/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// trySwitchDirectTextRoute 仅在确认未发送/未受理上游前探查同逻辑模型下一条同价/授权内候选线路：
//   - 严禁提高授权上限、严禁落 tasks 表；
//   - 若候选报价超原授权上限、余额不足或轮次预算不足，直接跳过并探查剩余候选；
//   - 找到可直切备线后，在单事务按统一锁序（活跃用户行 → 算力账户 → 账单）更新线路与成本快照。
func (svc Service) trySwitchDirectTextRoute(
	ctx context.Context,
	store *gorm.DB,
	actor Actor,
	req generationdto.DirectTextStepRequest,
	resolvedInput *directTextResolvedInput,
	operation, orderID string,
	current *directTextRouteSelection,
	excluded map[string]bool,
) (*directTextRouteSelection, bool, error) {
	if current == nil || strings.TrimSpace(current.logicalModelID) == "" {
		return nil, false, nil
	}
	if svc.deps.Channels.ResolveLogicalModelSelectionExcluding == nil {
		return nil, false, nil
	}
	hasBilling := strings.TrimSpace(orderID) != ""
	if hasBilling && svc.deps.Billing.ApplyRouteSwitch == nil {
		return nil, false, nil
	}
	maxAttempts := svc.maxFailoverAttempts()
	for try := 0; try < maxAttempts; try++ {
		excludeIDs := make([]string, 0, len(excluded))
		for id := range excluded {
			if id != "" {
				excludeIDs = append(excludeIDs, id)
			}
		}
		candidateInput := resolvedInput.toRouteInputMap(true)
		resolvedMap, routed, resolveErr := svc.deps.Channels.ResolveLogicalModelSelectionExcluding(
			store, actor, current.logicalModelID, candidateInput, "canvas_text", operation, excludeIDs,
		)
		if resolveErr != nil {
			if isFatalRouteSwitchError(resolveErr) {
				return nil, false, resolveErr
			}
			return nil, false, nil
		}
		if routed == nil || strings.TrimSpace(routed.Route.ID) == "" {
			return nil, false, nil
		}
		candidateRouteID := strings.TrimSpace(routed.Route.ID)
		if excluded[candidateRouteID] {
			return nil, false, nil
		}
		excluded[candidateRouteID] = true

		candidate, buildErr := svc.buildDirectTextRouteCandidate(ctx, store, actor, resolvedMap, routed, current.logicalModelID)
		if buildErr != nil {
			if isFatalRouteSwitchError(buildErr) {
				return nil, false, buildErr
			}
			continue
		}
		if !hasBilling {
			if activeErr := svc.ensureActiveUser(ctx, store, actor.ID); activeErr != nil {
				return nil, false, activeErr
			}
			return candidate, true, nil
		}
		switchReq, reqErr := directTextRouteSwitchRequest(orderID, actor.ID, candidate)
		if reqErr != nil {
			continue
		}
		switched := false
		txErr := store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			// 统一锁序：活跃用户行 → 算力账户 → 账单。
			if activeErr := svc.ensureActiveUserTx(ctx, tx, actor.ID); activeErr != nil {
				return activeErr
			}
			if lockErr := svc.lockTaskSettlementAccountTx(tx, orderID); lockErr != nil {
				return lockErr
			}
			switchReq.BeforeAdjust = func(holdDelta int64) error {
				return svc.validateDirectTextTurnBudgetTx(tx, actor.ID, req.AgentTurnID, req.MaxCreditsMicrocredits, holdDelta)
			}
			if _, applyErr := svc.deps.Billing.ApplyRouteSwitch(tx, switchReq); applyErr != nil {
				return applyErr
			}
			switched = true
			return nil
		})
		if txErr != nil {
			if isFatalRouteSwitchError(txErr) {
				return nil, false, txErr
			}
			if isSkippableCandidateRouteError(txErr) {
				continue
			}
			return nil, false, txErr
		}
		if switched {
			return candidate, true, nil
		}
	}
	return nil, false, nil
}

func (svc Service) buildDirectTextRouteCandidate(
	ctx context.Context,
	store *gorm.DB,
	actor Actor,
	resolvedMap map[string]any,
	routed *channelsvc.RoutedModel,
	logicalModelID string,
) (*directTextRouteSelection, error) {
	if routed == nil {
		return nil, errors.New("缺少候选线路")
	}
	protocolID := strings.TrimSpace(routed.ChannelModel.Protocol)
	if isWorkflowProviderProtocol(protocolID) {
		return nil, kernel.NewBusinessError(kernel.ReasonConflict, "候选线路为工作流协议，不支持切线")
	}
	return svc.finalizeDirectTextRouteSelection(ctx, store, actor, resolvedMap, routed, logicalModelID)
}

func directTextRouteSwitchRequest(orderID, userID string, candidate *directTextRouteSelection) (billingsvc.RouteSwitchRequest, error) {
	quoteReq, err := directTextQuoteRequest(userID, candidate)
	if err != nil {
		return billingsvc.RouteSwitchRequest{}, err
	}
	return billingsvc.RouteSwitchRequest{
		OrderID:               orderID,
		TaskID:                "",
		UserID:                userID,
		Capability:            "text",
		LogicalModelID:        candidate.logicalModelID,
		PricePolicy:           quoteReq.PricePolicy,
		ChannelID:             candidate.routeCtx.channel.ID,
		ModelKey:              strings.TrimSpace(candidate.routeCtx.row.ModelKey),
		PriceTierID:           quoteReq.PriceTierID,
		Quantity:              quoteReq.Quantity,
		BusinessQuantity:      quoteReq.BusinessQuantity,
		Context:               quoteReq.Context,
		ImageInputs:           quoteReq.ImageInputs,
		ImageOutputs:          quoteReq.ImageOutputs,
		ReferenceVideoCount:   quoteReq.ReferenceVideoCount,
		ReferenceVideoSeconds: quoteReq.ReferenceVideoSeconds,
	}, nil
}

func (svc Service) validateDirectTextTurnBudgetTx(tx *gorm.DB, userID, agentTurnID string, maxCreditsMicro, reserveDelta int64) error {
	agentTurnID = strings.TrimSpace(agentTurnID)
	if agentTurnID == "" {
		return nil
	}
	now := time.Now().UTC()
	effectiveMax := maxCreditsMicro
	if svc.deps.Agent.TurnBudgetLimits != nil {
		limits, found, err := svc.deps.Agent.TurnBudgetLimits(tx, userID, agentTurnID)
		if err != nil {
			return err
		}
		if found {
			if !limits.ExpiresAt.IsZero() && !now.Before(limits.ExpiresAt) {
				return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮轮次预算已过期")
			}
			if limits.MaxCreditsMicrocredits > 0 && (effectiveMax <= 0 || limits.MaxCreditsMicrocredits < effectiveMax) {
				effectiveMax = limits.MaxCreditsMicrocredits
			}
		}
	}
	if reserveDelta > 0 && effectiveMax > 0 && svc.deps.Billing.HeldCreditsForAgentTurn != nil {
		held, err := svc.deps.Billing.HeldCreditsForAgentTurn(tx, userID, agentTurnID)
		if err != nil {
			return err
		}
		if held+reserveDelta > effectiveMax {
			return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮 Agent 积分预算不足")
		}
	}
	return nil
}

// settleDirectTextSuccess 在单事务内按统一锁序完成真实 Token 用量固化与账单结算：
// 算力账户锁 → RecordBillingTokenUsage（如有 usage body）→ FinalizeTaskOutcomeInTx(Delivered: true)。
func (svc Service) settleDirectTextSuccess(store *gorm.DB, orderID string, sel *directTextRouteSelection, usageBody []byte) error {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return nil
	}
	settleCtx, cancel := kernel.BoundedContext(15 * time.Second)
	defer cancel()
	return store.WithContext(settleCtx).Transaction(func(tx *gorm.DB) error {
		if err := svc.lockTaskSettlementAccountTx(tx, orderID); err != nil {
			return err
		}
		var recordErr error
		recorded := false
		if len(usageBody) > 0 && svc.deps.Billing.RecordBillingTokenUsage != nil {
			recordErr = svc.deps.Billing.RecordBillingTokenUsage(tx, orderID, usageBody)
			recorded = recordErr == nil
		}
		evidence := billingdto.SettlementEvidence{
			TaskType:          "canvas_text",
			ModelKey:          kernel.FirstNonBlankRaw(sel.routeCtx.row.ModelKey, sel.logicalCode),
			ChannelID:         sel.routeCtx.channel.ID,
			Capability:        "text",
			SubmissionOutcome: billingdto.SubmissionOutcomeAccepted,
			ProviderSubmitted: true,
			UpstreamSucceeded: true,
			Delivered:         true,
			RecordedAt:        time.Now().UTC().Format(time.RFC3339),
		}
		if svc.deps.Billing.ParseTokenUsage != nil {
			evidence.TokenUsage = svc.tokenUsageEvidence(usageBody, "text")
		} else if !recorded {
			msg := "缺少上游 Token 用量响应"
			if recordErr != nil {
				msg = recordErr.Error()
			}
			evidence.TokenUsage = &billingdto.SettlementTokenUsage{Available: false, Error: msg}
		}
		return svc.finalizeTaskOutcomeInTx(tx, orderID, billingdto.TaskSettlementOutcome{
			Status:   billingdto.TaskOutcomeSucceeded,
			Evidence: evidence,
		})
	})
}

// settleDirectTextFailure 在单事务内收敛失败/取消账单：
// 确认未提交上游（not_submitted）自动退款；已发送/流中断/未知（Review=true）收敛 uncertain，绝不静默退款。
func (svc Service) settleDirectTextFailure(
	store *gorm.DB,
	orderID string,
	sel *directTextRouteSelection,
	outcomeStatus, submissionOutcome string,
	requiresReview bool,
	cause error,
) error {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return nil
	}
	settleCtx, cancel := kernel.BoundedContext(15 * time.Second)
	defer cancel()
	reason := kernel.FirstNonBlankRaw(causeText(cause), "同步模型步失败")
	if outcomeStatus == billingdto.TaskOutcomeCancelled {
		if requiresReview {
			reason = "同步模型步取消时上游状态未知，待人工核对"
		} else {
			reason = "同步模型步在发送前取消"
		}
	}
	evidence := billingdto.SettlementEvidence{
		TaskType:          "canvas_text",
		ModelKey:          kernel.FirstNonBlankRaw(sel.routeCtx.row.ModelKey, sel.logicalCode),
		ChannelID:         sel.routeCtx.channel.ID,
		Capability:        "text",
		SubmissionOutcome: submissionOutcome,
		ProviderSubmitted: !(!requiresReview && submissionOutcome == billingdto.SubmissionOutcomeNotSubmitted),
		UpstreamFailed:    !requiresReview && submissionOutcome == billingdto.SubmissionOutcomeNotSubmitted,
		Delivered:         false,
		Summary:           kernel.TruncateRunes(strings.TrimSpace(reason), 240),
		RecordedAt:        time.Now().UTC().Format(time.RFC3339),
	}
	return store.WithContext(settleCtx).Transaction(func(tx *gorm.DB) error {
		if err := svc.lockTaskSettlementAccountTx(tx, orderID); err != nil {
			return err
		}
		return svc.finalizeTaskOutcomeInTx(tx, orderID, billingdto.TaskSettlementOutcome{
			Status:   outcomeStatus,
			Reason:   kernel.TruncateRunes(strings.TrimSpace(reason), 400),
			Review:   requiresReview,
			Evidence: evidence,
		})
	})
}

func (svc Service) withDirectTextAnalytics(
	ctx context.Context,
	userID, traceID, requestID, orderID, operation string,
	routeRun int,
	sel *directTextRouteSelection,
) context.Context {
	meta := logssvc.ProviderAnalyticsContext{
		UserID:           userID,
		TaskID:           "",
		TraceID:          traceID,
		RequestID:        requestID,
		BillingOrderID:   orderID,
		ChannelID:        sel.routeCtx.channel.ID,
		ChannelName:      kernel.FirstNonBlankRaw(sel.routeCtx.channel.Name, sel.routeCtx.row.ChannelLabel),
		ChannelKeyID:     sel.routeCtx.channel.SelectedKeyID,
		ChannelKeyMasked: sel.routeCtx.channel.SelectedKeyMasked,
		Model:            kernel.FirstNonBlankRaw(sel.routeCtx.row.ModelKey, sel.logicalCode),
		Capability:       "text",
		Operation:        operation,
		RouteRun:         routeRun,
	}
	meta.APICallProtocol.ProtocolPluginID = strings.TrimSpace(sel.routeCtx.binding.PluginID)
	meta.APICallProtocol.ProtocolPluginVersion = strings.TrimSpace(sel.routeCtx.binding.Version)
	meta.APICallProtocol.ProtocolProviderID = kernel.FirstNonBlankRaw(strings.TrimSpace(sel.routeCtx.binding.ProviderID), strings.TrimSpace(sel.routeCtx.row.Protocol))
	return context.WithValue(kernel.EnsureContext(ctx), logssvc.ProviderAnalyticsKey{}, meta)
}

// emitDirectTextFallbackLog 在出站执行器尚未记录日志就发生失败时，于事务外补写一条归属 source="agent" 的 api_call_logs。
func (svc Service) emitDirectTextFallbackLog(
	ctx context.Context,
	userID, traceID, requestID, orderID, operation string,
	routeRun int,
	sel *directTextRouteSelection,
	statusCode int,
	cause error,
) {
	if svc.deps.Logs.LogUpstreamCall == nil {
		return
	}
	logCtx, cancel := kernel.BoundedContext(10 * time.Second)
	defer cancel()
	logCtx = svc.withDirectTextAnalytics(logCtx, userID, traceID, requestID, orderID, operation, routeRun, sel)
	svc.deps.Logs.LogUpstreamCall(logCtx, generationdto.TaskLogEntry{
		UserID:           userID,
		TaskID:           "",
		TraceID:          traceID,
		RequestID:        requestID,
		BillingOrderID:   orderID,
		Source:           "agent",
		Path:             "/direct-text-step",
		Method:           http.MethodPost,
		RequestKind:      requestKindCreate,
		Model:            kernel.FirstNonBlankRaw(sel.routeCtx.row.ModelKey, sel.logicalCode),
		ChannelID:        sel.routeCtx.channel.ID,
		ChannelName:      kernel.FirstNonBlankRaw(sel.routeCtx.channel.Name, sel.routeCtx.row.ChannelLabel),
		ChannelKeyID:     sel.routeCtx.channel.SelectedKeyID,
		ChannelKeyMasked: sel.routeCtx.channel.SelectedKeyMasked,
		Capability:       "text",
		StatusCode:       statusCode,
		Error:            causeText(cause),
		RouteRun:         routeRun,
		Billable:         false,
	})
}

func (svc Service) buildDirectTextSuccessResult(
	store *gorm.DB,
	req generationdto.DirectTextStepRequest,
	sel *directTextRouteSelection,
	thinkingLevel, orderID string,
	out map[string]any,
) *generationdto.DirectTextStepResult {
	result := &generationdto.DirectTextStepResult{
		ThinkingLevel:  thinkingLevel,
		RouteID:        sel.routeID,
		ChannelID:      sel.routeCtx.channel.ID,
		BillingOrderID: orderID,
		Billing:        svc.directTextBillingMap(store, orderID),
		TaskFacts: map[string]any{
			"submissionOutcome": billingdto.SubmissionOutcomeAccepted,
			"diagnosticId":      kernel.FirstNonBlankRaw(strings.TrimSpace(req.ClientTaskID), orderID),
			"taskSubmitted":     true,
			"canRetry":          false,
		},
	}
	if out != nil {
		if text, ok := out["text"].(string); ok {
			result.Text = text
		}
		if reasoning, ok := out["reasoning"].(string); ok {
			result.Reasoning = reasoning
		}
		if rawCalls, ok := out["toolCalls"]; ok && rawCalls != nil {
			result.ToolCalls = extractDirectToolCalls(rawCalls)
		}
		if rawItems, ok := out["responseItems"]; ok && rawItems != nil {
			result.ResponseItems = extractDirectResponseItems(rawItems)
		}
		if usage, ok := out["usage"].(map[string]any); ok && len(usage) > 0 {
			result.Usage = usage
		}
		if execFacts, ok := out["execution"].(map[string]any); ok && len(execFacts) > 0 {
			result.Execution = execFacts
			if wire, ok := execFacts["wire"].(string); ok {
				result.Wire = strings.TrimSpace(wire)
			}
			if cw, ok := directFactInt64(execFacts["contextWindow"]); ok && cw > 0 {
				result.ContextWindow = int(cw)
			}
			if maxOut, ok := directFactInt64(execFacts["maxOutputTokens"]); ok && maxOut > 0 {
				result.MaxOutputTokens = int(maxOut)
			}
			if inTok, ok := directFactInt64(execFacts["inputTokens"]); ok && inTok >= 0 {
				v := inTok
				result.InputTokens = &v
			}
		}
	}
	return result
}

func (svc Service) buildDirectTextFailureResult(
	store *gorm.DB,
	req generationdto.DirectTextStepRequest,
	sel *directTextRouteSelection,
	thinkingLevel, orderID, submissionOutcome string,
	cancelled, timedOut bool,
	lastHTTPCode int,
	cause error,
) *generationdto.DirectTextStepResult {
	code, retryable, message := classifyDirectTextFailure(cancelled, timedOut, lastHTTPCode, cause)
	retryClass := retryClassForOutcome(submissionOutcome)
	taskSubmitted := submissionOutcome == billingdto.SubmissionOutcomeAccepted || submissionOutcome == billingdto.SubmissionOutcomeUnknown
	safeMsg := generationsvc.SafeTaskErrorMessage(message)
	return &generationdto.DirectTextStepResult{
		ThinkingLevel:  thinkingLevel,
		RouteID:        sel.routeID,
		ChannelID:      sel.routeCtx.channel.ID,
		BillingOrderID: orderID,
		Billing:        svc.directTextBillingMap(store, orderID),
		TaskFacts: map[string]any{
			"code":              code,
			"submissionOutcome": submissionOutcome,
			"retryClass":        retryClass,
			"diagnosticId":      kernel.FirstNonBlankRaw(strings.TrimSpace(req.ClientTaskID), orderID),
			"safeMessage":       safeMsg,
			"taskSubmitted":     taskSubmitted,
			"canRetry":          !taskSubmitted && retryable,
		},
		ErrorCode: code,
		Error:     message,
		Retryable: retryable,
	}
}

func (svc Service) directTextBillingMap(store *gorm.DB, orderID string) map[string]any {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return nil
	}
	order, err := svc.getBillingOrder(store, orderID)
	if err != nil || order == nil {
		return nil
	}
	summary := taskBillingSummary(*order)
	out := map[string]any{
		"orderId":              order.ID,
		"amountMicrocredits":   summary.AmountMicrocredits,
		"reservedMicrocredits": summary.ReservedMicrocredits,
		"refundedMicrocredits": summary.RefundedMicrocredits,
		"status":               summary.Status,
	}
	if summary.ChargedMicrocredits != nil {
		out["chargedMicrocredits"] = *summary.ChargedMicrocredits
	}
	return out
}

func classifyDirectTextFailure(cancelled, timedOut bool, lastHTTPCode int, cause error) (code string, retryable bool, message string) {
	if cancelled {
		return "cancelled", false, "模型步已取消"
	}
	if timedOut {
		return string(kernel.ReasonStepTimeout), true, "单步模型调用超时"
	}
	message = kernel.TruncateRunes(strings.TrimSpace(causeText(cause)), 300)
	var appErr *kernel.AppError
	if errors.As(cause, &appErr) && appErr != nil {
		if appErr.Reason != "" {
			code = string(appErr.Reason)
		}
		if appErr.Retryable || appErr.Status == 429 || appErr.Status >= 500 ||
			appErr.Reason == kernel.ReasonStepTimeout || appErr.Reason == kernel.ReasonOutputIncomplete ||
			appErr.Reason == kernel.ReasonBadGateway || appErr.Reason == kernel.ReasonTimeout || appErr.Reason == kernel.ReasonUnavailable {
			retryable = true
		}
		if strings.TrimSpace(appErr.Error()) != "" {
			message = strings.TrimSpace(appErr.Error())
		}
	}
	if lastHTTPCode == 429 || lastHTTPCode >= 500 || lastHTTPCode == 408 {
		retryable = true
		if code == "" {
			code = fmt.Sprintf("http_%d", lastHTTPCode)
		}
	}
	if code == "" {
		if lastHTTPCode > 0 && taskstate.IsDefinitiveRejectionStatus(lastHTTPCode) {
			code = fmt.Sprintf("http_%d", lastHTTPCode)
		} else {
			code = "model_step_failed"
		}
	}
	if message == "" {
		message = "模型调用失败"
	}
	return code, retryable, message
}

func extractDirectToolCalls(raw any) []protocol.AgentToolCall {
	switch typed := raw.(type) {
	case []protocol.AgentToolCall:
		return typed
	case []any:
		calls := make([]protocol.AgentToolCall, 0, len(typed))
		for _, item := range typed {
			if call, ok := parseDirectToolCallItem(item); ok {
				calls = append(calls, call)
			}
		}
		return calls
	case []map[string]any:
		calls := make([]protocol.AgentToolCall, 0, len(typed))
		for _, item := range typed {
			if call, ok := parseDirectToolCallItem(item); ok {
				calls = append(calls, call)
			}
		}
		return calls
	default:
		return nil
	}
}

func parseDirectToolCallItem(raw any) (protocol.AgentToolCall, bool) {
	object, ok := raw.(map[string]any)
	if !ok || object == nil {
		return protocol.AgentToolCall{}, false
	}
	name := stringValueAny(object["name"])
	rawArgs := object["arguments"]
	if fn, ok := object["function"].(map[string]any); ok {
		if name == "" {
			name = stringValueAny(fn["name"])
		}
		if rawArgs == nil {
			rawArgs = fn["arguments"]
		}
	}
	argsText := ""
	switch typed := rawArgs.(type) {
	case string:
		argsText = typed
	case nil:
		argsText = ""
	default:
		if encoded, err := json.Marshal(typed); err == nil {
			argsText = string(encoded)
		}
	}
	issue := stringValueAny(object["argumentsError"])
	if issue == "" {
		issue = protocol.ToolArgumentsIssue(argsText)
	}
	return protocol.AgentToolCall{
		ID:               strings.TrimSpace(stringValueAny(object["id"])),
		Name:             strings.TrimSpace(name),
		Arguments:        argsText,
		ThoughtSignature: stringValueAny(object["thoughtSignature"]),
		ArgumentsError:   issue,
	}, true
}

func extractDirectResponseItems(raw any) []map[string]any {
	switch typed := raw.(type) {
	case []map[string]any:
		return typed
	case []any:
		out := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			if object, ok := item.(map[string]any); ok {
				out = append(out, object)
			}
		}
		return out
	default:
		return nil
	}
}

func directFactInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case float64:
		if typed >= 0 && float64(int64(typed)) == typed {
			return int64(typed), true
		}
	case json.Number:
		if n, err := typed.Int64(); err == nil {
			return n, true
		}
	}
	return 0, false
}
