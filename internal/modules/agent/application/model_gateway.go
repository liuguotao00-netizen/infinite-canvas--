package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"mfncanvas/internal/modules/agent/application/mediainspect"
	"mfncanvas/internal/modules/agent/application/prompting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/agentbudget"
)

const maxModelStepAttempts = 3

const toolCorrectionExhaustedMessage = "连续 3 批工具参数未通过校验，已停止自动纠偏；请修正参数、拆分调用或更换模型后重试"

// loadActiveRun 读取活跃 Run 并返回其状态。
func (s *Service) loadActiveRun(ctx context.Context, runID string) (*agentdto.AgentRun, *runState, error) {
	run, found, err := s.store.GetRun(ctx, runID)
	if err != nil {
		return nil, nil, err
	}
	if !found || run == nil {
		return nil, nil, ErrRunClosed
	}
	if !agentservice.IsActiveStatus(run.Status) {
		return nil, nil, ErrRunClosed
	}
	state, err := parseRunState(run.StateJSON)
	if err != nil {
		return nil, nil, err
	}
	return run, state, nil
}

// loadActiveRunFenced 读取活跃 Run 并强制校验不可变 RunLeaseFence 与租约有效期；
// 租约被其他实例接管或过期时返回 ErrStaleLease，杜绝从 DB 重读新租约绕过 Fencing。
func (s *Service) loadActiveRunFenced(ctx context.Context, fence agentdto.RunLeaseFence) (*agentdto.AgentRun, *runState, error) {
	if !fence.Valid() {
		return nil, nil, ErrStaleLease
	}
	run, state, err := s.loadActiveRun(ctx, fence.RunID)
	if err != nil {
		return nil, nil, err
	}
	if run.LeaseOwner != fence.LeaseOwner || run.LeaseEpoch != fence.LeaseEpoch {
		return nil, nil, ErrStaleLease
	}
	if run.LeaseExpiresAt != nil && !run.LeaseExpiresAt.After(time.Now().UTC()) {
		return nil, nil, ErrStaleLease
	}
	return run, state, nil
}

// HandleModel 处理 Bridge /model：Pi 虚拟 Provider 的同步流式模型步请求。
// 严格绑定会话不可变 RunLeaseFence：所有状态写回、流式事件、预算停止与工具预写回执必须通过 fence CAS；
// 直接调用 ModelStepPort.ExecuteTextStep 走内存流式回调，不再写异步 tasks 表或轮询 task_text_delta。
func (s *Service) HandleModel(ctx context.Context, fence agentdto.RunLeaseFence, req agentdto.BridgeModelRequest) (agentdto.BridgeModelResponse, error) {
	prep, earlyResp, err := s.prepareModelStep(ctx, fence, req)
	if err != nil {
		return agentdto.BridgeModelResponse{}, err
	}
	if earlyResp != nil {
		return *earlyResp, nil
	}

	runID := fence.RunID
	run := prep.run
	state := prep.state
	step := prep.step
	consumedHideRead := prep.consumedHideRead

	maxCreditsMicro, _ := agentbudget.CreditsToMicrocredits(run.MaxCredits)
	overrideOffNext := false
	boostOutputNext := false
	var lastResult agentdto.ModelStepResult
	startAttempt := state.Attempt
	if startAttempt < 1 {
		startAttempt = 1
	}
	previousAttemptRoute := ""
	for attempt := startAttempt; attempt <= maxModelStepAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return agentdto.BridgeModelResponse{ErrorCode: "aborted", Error: err.Error(), Retryable: false}, nil
		}
		downgradeThinking := overrideOffNext
		overrideOffNext = false
		boostOutputBudget := boostOutputNext
		boostOutputNext = false
		thinkingLevel := state.UserThinkingLevel
		// 每次尝试都按当前模型能力校验 thinking 档位（路由切换后能力可能变化）。
		thinkingLevel = agentservice.ResolveThinkingLevel(thinkingLevel, state.Model.ThinkingDefault, state.Model.ThinkingLevels, state.Model.SupportsThinking)
		if attempt > 1 && prep.selection.LogicalModelID != "" && s.ports.Media.Catalog != nil {
			resolved, resolveErr := s.ports.Media.Catalog.ResolveTextModel(ctx, run.UserID, prep.selection, state.TriedRouteIDs)
			if resolveErr == nil && resolved.RouteID != "" && resolved.RouteID != state.Model.RouteID {
				previousRoute := state.Model.RouteID
				thinkingLevel = agentservice.ResolveThinkingLevel(state.UserThinkingLevel, resolved.ThinkingDefault, resolved.ThinkingLevels, resolved.SupportsThinking)
				latest, err := s.emitFencedStateEvent(ctx, fence, agentdto.EventRouteChanged, agentdto.RouteChangedPayload{
					FromRouteID: previousRoute, ToRouteID: resolved.RouteID, Step: step,
				}, nil, func(st *runState) {
					st.Attempt = attempt
					st.Model = resolved
					st.RouteID = resolved.RouteID
				})
				if err != nil {
					return agentdto.BridgeModelResponse{}, err
				}
				state = latest
			}
		}
		if downgradeThinking {
			thinkingLevel = "off"
		}
		if attempt > startAttempt {
			// 重试/换路由只失效对应尝试；迟到失效由仓储层按 step/attempt 拦截，不会清除新尝试。
			reason := "retry"
			if state.Model.RouteID != previousAttemptRoute && previousAttemptRoute != "" {
				reason = "route_changed"
			}
			if _, err := s.appendPureUsageEvent(ctx, runID, fence.LeaseOwner, fence.LeaseEpoch, agentservice.NewModelInputInvalidated(step, attempt-1, reason)); errors.Is(err, ErrStaleLease) {
				return agentdto.BridgeModelResponse{}, err
			}
		}
		attemptModel := state.Model
		attemptRouteID := state.RouteID
		latestAttemptState, err := s.mutateStateFenced(ctx, fence, nil, func(st *runState) {
			st.Attempt = attempt
			st.Model = attemptModel
			st.RouteID = attemptRouteID
			st.ExposedToolNames = prep.exposedToolNames
			if consumedHideRead {
				st.HideReadToolsForNextStep = false
			}
		})
		if err != nil {
			return agentdto.BridgeModelResponse{}, err
		}
		state = latestAttemptState
		consumedHideRead = false
		routeKey := kernel.FirstNonEmpty(state.Model.RouteID, state.Model.ChannelID+"/"+state.Model.ModelKey)
		// 每次切换路由后重新计算上下文窗口预算，先缩短可重查旧回执，再保留最近的完整用户轮次。
		messages := prep.canonicalMessages
		messageSources := prep.canonicalSources
		if !state.Model.SupportsImages && mediainspect.CanonicalMessagesContainImages(messages) {
			return agentdto.BridgeModelResponse{
				ErrorCode: "vision_not_supported",
				Error:     "切换后的文本模型路由不支持图片输入，无法携带画布图片继续执行",
				Retryable: false, ThinkingLevel: thinkingLevel, RouteID: state.Model.RouteID,
			}, nil
		}
		counter := s.tokenCounterForRun(runID, state.Model.RouteID+"|"+state.Model.ModelKey)
		// 优先使用逻辑模型多路线安全交集预算，避免主线切备线后上下文超限。
		window, reserve := int(state.Model.SafeContextWindow), int(state.Model.SafeMaxTokens)
		if window <= 0 {
			window = int(state.Model.ContextWindow)
		}
		if reserve <= 0 {
			reserve = int(state.Model.MaxTokens)
		}
		fixedTokens := agentservice.EstimateFixedContextTokens(counter, prep.systemPrompt, prep.tools, req.ToolChoice, req.ResponseFormat)
		trimmed, keptIndexes, ok := agentservice.TrimContextWindowMapped(messages, fixedTokens, window, reserve, counter)
		if !ok {
			return agentdto.BridgeModelResponse{ErrorCode: "context_budget_exceeded", Error: "当前完整轮次与工具定义估算 Token 已超出模型窗口，请缩短输入或切换模型"}, nil
		}
		messages = trimmed
		messageSources = remapMessageSources(messageSources, keptIndexes, len(messages))
		trustedEstimate := true
		estimate := prompting.EstimateModelInputUsage(prep.systemSections, messages, messageSources, prep.tools, req.ToolChoice, req.ResponseFormat, counter)
		if estimate.Available {
			var estWindow, estMaxOutput, estBudget int64
			// 仅当当前模型/逻辑路线已显式配置安全上下文窗口时附带输入预算，
			// 让流式思考期间（gateway_estimate）即可稳定展示完整彩色分段进度条槽，避免生成中进度槽消失、结束后才闪烁出现。
			if state.Model.ContextWindowConfigured && window > 0 {
				estWindow = int64(window)
				if reserve > 0 {
					estMaxOutput = int64(reserve)
				}
				if budget, ok := agentservice.ComputeContextInputBudget(estWindow, estMaxOutput); ok {
					estBudget = budget
				}
			}
			if _, err := s.appendPureUsageEvent(ctx, runID, fence.LeaseOwner, fence.LeaseEpoch, agentservice.NewModelInputAvailable(step, attempt, agentdto.ContextUsageSourceGatewayEstimate, estimate.Tokens, estimate.Breakdown, estWindow, estMaxOutput, estBudget)); errors.Is(err, ErrStaleLease) {
				return agentdto.BridgeModelResponse{}, err
			}
		}
		// 同步流式模型步仅在首次流式到达时写一次 message_start 检查点，后续 token 纯内存直推 EventBroker。
		streamAttempt := newModelStreamAttempt(state.ActiveMessageID, state.ActiveMessageStarted)
		stepCtx, cancelStep := context.WithCancel(ctx)
		var staleMu sync.Mutex
		var staleErr error
		onDelta := func(kind, delta string) {
			if delta == "" {
				return
			}
			if emitErr := s.emitModelStreamDelta(stepCtx, fence, streamAttempt, kind, delta); errors.Is(emitErr, ErrStaleLease) {
				staleMu.Lock()
				if staleErr == nil {
					staleErr = emitErr
				}
				staleMu.Unlock()
				cancelStep()
			}
		}
		input := agentdto.ModelStepInput{
			UserID: run.UserID, RunID: run.ID, ConversationID: run.ConversationID, ProjectID: run.ProjectID,
			Step: step, Attempt: state.Attempt,
			IdempotencyKey:         fmt.Sprintf("agent:%s:step:%d:attempt:%d:route:%s", run.ID, step, state.Attempt, routeKey),
			AgentTurnID:            run.AgentTurnID,
			MaxCredits:             run.MaxCredits,
			MaxCreditsMicrocredits: maxCreditsMicro,
			Model:                  state.Model,
			ThinkingLevel:          thinkingLevel,
			BoostOutputBudget:      boostOutputBudget,
			SystemPrompt:           prep.systemPrompt,
			Messages:               messages,
			Tools:                  prep.tools,
			ToolChoice:             req.ToolChoice,
			ResponseFormat:         req.ResponseFormat,
			Metadata: map[string]any{
				"source": "agent", "agentRunId": run.ID, "agentStep": step, "agentAttempt": state.Attempt,
				"agentRouteId": state.Model.RouteID,
			},
		}
		result, stepErr := s.ports.Execution.ModelStep.ExecuteTextStep(stepCtx, input, onDelta)
		cancelStep()
		staleMu.Lock()
		capturedStaleErr := staleErr
		staleMu.Unlock()
		if capturedStaleErr != nil {
			return agentdto.BridgeModelResponse{}, capturedStaleErr
		}
		// 流式 delta 回调可能在其他事务里更新了 Attempt 计数、消息 ID 与增量游标，使用 fence 复核并重读状态。
		freshRun, freshState, loadErr := s.loadActiveRunFenced(ctx, fence)
		if loadErr != nil {
			if errors.Is(loadErr, ErrStaleLease) {
				return agentdto.BridgeModelResponse{}, loadErr
			}
		} else if freshRun != nil && freshState != nil {
			run = freshRun
			state = freshState
		}
		if stepErr != nil {
			if result.ErrorCode == "" {
				result.ErrorCode = "model_step_error"
			}
			if result.Error == "" {
				result.Error = stepErr.Error()
			}
		}
		// Pi、供应商连续性和历史只接收正文；无正文的元数据不触发额外付费重试。
		body, tail, marked := strings.Cut(result.Text, agentservice.SuggestionFence)
		reasoning, _, reasoningMarked := strings.Cut(result.Reasoning, agentservice.SuggestionFence)
		result.Reasoning = reasoning
		// 原始响应项也会进入连续性记录和完成事件，不能保留带尾部的推理副本。
		if marked || reasoningMarked {
			result.ResponseItems = nil
		}
		if marked {
			result.Text = strings.TrimRight(body, " \r\n\t")
			if result.Text == "" && len(result.ToolCalls) == 0 && result.ErrorCode == "" && result.Error == "" {
				result.ErrorCode, result.Error, result.Retryable = "missing_reply", "模型没有返回正文", false
			}
		}
		lastResult = result
		failed := result.ErrorCode != "" || strings.TrimSpace(result.Error) != ""
		if !failed && strings.TrimSpace(result.Text) == "" && len(result.ToolCalls) == 0 {
			result.ErrorCode = "empty_output"
			result.Error = "模型没有返回内容"
			failed = true
		}
		if !failed {
			return s.commitModelStepSuccess(ctx, fence, prep, run, state, attempt, thinkingLevel, estimate, trustedEstimate, streamAttempt, result, marked, tail)
		}

		nextState, nextOverrideOff, nextBoostOutput, failedRouteID, finalResp, failErr := s.handleModelStepFailure(ctx, fence, step, attempt, thinkingLevel, streamAttempt, state, result)
		if failErr != nil {
			return agentdto.BridgeModelResponse{}, failErr
		}
		state = nextState
		overrideOffNext = nextOverrideOff
		boostOutputNext = nextBoostOutput
		previousAttemptRoute = failedRouteID
		if finalResp != nil {
			return *finalResp, nil
		}
	}
	return agentdto.BridgeModelResponse{ErrorCode: lastResult.ErrorCode, Error: lastResult.Error, Retryable: true}, nil
}

// modelStepTaskFactsAllowRetry 校验同步模型步返回的 TaskFacts 与账单状态是否允许换幂等键重试：
//   - 账单处于 uncertain/settled（上游结果不明或已实扣）时严禁重试；
//   - taskSubmitted=true 或 submissionOutcome 为 accepted/unknown 时严禁重试；
//   - 携带显式 canRetry 时必须为 true；携带提交事实但未显式允许 canRetry=true 时按 fail-closed 禁止重试。
func modelStepTaskFactsAllowRetry(facts, billing map[string]any) bool {
	if billing != nil {
		status := strings.ToLower(strings.TrimSpace(fmt.Sprint(billing["status"])))
		if status == "uncertain" || status == "settled" {
			return false
		}
	}
	if len(facts) == 0 {
		return true
	}
	if submitted, exists := modelStepBoolFact(facts, "taskSubmitted"); exists && submitted {
		return false
	}
	if outcome, ok := facts["submissionOutcome"].(string); ok {
		switch strings.ToLower(strings.TrimSpace(outcome)) {
		case "accepted", "unknown":
			return false
		}
	}
	if canRetry, exists := modelStepBoolFact(facts, "canRetry"); exists {
		return canRetry
	}
	if _, hasSubmitted := facts["taskSubmitted"]; hasSubmitted {
		return false
	}
	if _, hasOutcome := facts["submissionOutcome"]; hasOutcome {
		return false
	}
	return true
}

func modelStepBoolFact(facts map[string]any, key string) (bool, bool) {
	if facts == nil {
		return false, false
	}
	raw, exists := facts[key]
	if !exists {
		return false, false
	}
	val, ok := raw.(bool)
	if !ok {
		return false, true
	}
	return val, true
}
