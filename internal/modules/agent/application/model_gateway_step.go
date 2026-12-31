package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"mfncanvas/internal/modules/agent/application/mediainspect"
	"mfncanvas/internal/modules/agent/application/memory"
	"mfncanvas/internal/modules/agent/application/prompting"
	"mfncanvas/internal/modules/agent/application/toolgate"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// preparedModelStep 汇总单次 HandleModel 准备阶段计算出的只读上下文与初始状态。
type preparedModelStep struct {
	run               *agentdto.AgentRun
	state             *runState
	step              int
	resuming          bool
	selection         agentdto.ModelSelection
	toolPolicy        agentdto.ToolPolicy
	toolDecisions     map[string]toolgate.Decision
	systemPrompt      string
	systemSections    []promptSection
	canonicalMessages []map[string]any
	canonicalSources  []messageSource
	exposedSchemas    map[string]map[string]any
	exposedToolNames  []string
	tools             []map[string]any
	consumedHideRead  bool
	enableCandidates  bool
}

// prepareModelStep 执行模型步前置守卫、预算/纠偏检查、步骤推进、模型解析、系统提示词构造与历史消息修复。
// 若前置条件直接触发可返回给 Bridge 的业务响应，则 earlyResp 非空。
func (s *Service) prepareModelStep(
	ctx context.Context,
	fence agentdto.RunLeaseFence,
	req agentdto.BridgeModelRequest,
) (preparedModelStep, *agentdto.BridgeModelResponse, error) {
	if !fence.Valid() {
		return preparedModelStep{}, nil, ErrStaleLease
	}
	if req.RunID != "" && req.RunID != fence.RunID {
		return preparedModelStep{}, nil, ErrStaleLease
	}
	if req.ProtocolVersion != agentdto.BridgeProtocolVersion {
		return preparedModelStep{}, &agentdto.BridgeModelResponse{ErrorCode: "protocol_version_mismatch", Error: "Bridge 协议版本不一致"}, nil
	}
	runID := fence.RunID
	run, state, err := s.loadActiveRunFenced(ctx, fence)
	if err != nil {
		if errors.Is(err, ErrRunClosed) {
			return preparedModelStep{}, &agentdto.BridgeModelResponse{ErrorCode: "run_closed", Error: "Run 已结束"}, nil
		}
		return preparedModelStep{}, nil, err
	}
	active, guardErr := s.accountActive(ctx, run.UserID)
	if guardErr != nil {
		return preparedModelStep{}, nil, guardErr
	}
	if !active {
		_ = s.cancelRunForDisabledAccount(ctx, run.ID)
		return preparedModelStep{}, &agentdto.BridgeModelResponse{ErrorCode: accountDisabledCode, Error: "账号已被禁用或不存在", Retryable: false}, nil
	}
	// 正预算/任务数/视频秒数耗尽：使用不可变 fence 在锁行内原地更新状态并收敛对应等待/审批，不继续收费建单。
	if code, message := s.runBudgetStop(ctx, run, state); code != "" {
		latest, err := s.mutateStateFenced(ctx, fence, nil, func(st *runState) {
			st.BudgetStoppedCode = code
			st.BudgetStoppedMessage = message
			st.LastErrorCode = code
			st.LastErrorMessage = message
			st.InFlightStep = 0
			st.Attempt = 0
		})
		if err != nil {
			return preparedModelStep{}, nil, err
		}
		state = latest
		if err := s.markRunBudgetStopped(ctx, fence, code, message); err != nil {
			return preparedModelStep{}, nil, err
		}
		return preparedModelStep{}, &agentdto.BridgeModelResponse{
			ErrorCode: code, Error: message, Retryable: false, ThinkingLevel: state.ThinkingLevel, RouteID: state.Model.RouteID,
		}, nil
	}
	// 已进入停止自动纠偏状态：不再发起新的模型步，明确报告原因。
	if state.ToolCorrectionExhausted {
		latest, err := s.mutateStateFenced(ctx, fence, nil, func(st *runState) {
			st.LastErrorCode = "tool_arguments_correction_exhausted"
			st.LastErrorMessage = toolCorrectionExhaustedMessage
			st.InFlightStep = 0
			st.Attempt = 0
		})
		if err != nil {
			return preparedModelStep{}, nil, err
		}
		state = latest
		return preparedModelStep{}, &agentdto.BridgeModelResponse{
			ErrorCode: "tool_arguments_correction_exhausted", Error: toolCorrectionExhaustedMessage, Retryable: false,
			ThinkingLevel: state.ThinkingLevel, RouteID: state.Model.RouteID,
		}, nil
	}
	// 后续模型步是恢复载荷已消费的持久证据；快照未到达时先持久待确认标记。
	if err := s.consumeResumeWaitingIfNeeded(ctx, fence, run, state, req.Messages); err != nil && !errors.Is(err, errNoop) {
		return preparedModelStep{}, nil, err
	}
	if s.ports.Execution.ModelStep == nil {
		return preparedModelStep{}, &agentdto.BridgeModelResponse{ErrorCode: "model_port_unavailable", Error: "模型执行端口未配置"}, nil
	}
	toolPolicy, policyErr := s.loadToolPolicy(ctx, runID, run.UserID, "model")
	if policyErr != nil {
		return preparedModelStep{}, &agentdto.BridgeModelResponse{ErrorCode: "policy_unavailable", Error: "工具配置暂不可用，请稍后重试"}, nil
	}
	allowedToolDefinitions, toolDecisions := toolgate.Evaluate(toolRuntimeContext(state), toolPolicy)
	allowedToolSpecs := toolSpecsFromDefinitions(allowedToolDefinitions)

	resuming := state.InFlightStep > 0
	step := state.InFlightStep
	state.Suggestions = nil
	// 新的模型步代表新的工具批次，清空上一批已完成动作摘要。
	state.CompletedBatchActions = nil
	if !resuming {
		state.TextFence, state.ReasoningFence = false, false
		// 仅在上一完整批次无参数问题且产生有效写/恢复进展时重置连续步计数，防止穿插只读查询无限绕过。
		if state.Step > 0 && agentservice.ShouldResetConsecutiveInvalidArgumentSteps(state.StepHadInvalidArguments, state.StepHadEffectiveProgress) {
			state.InvalidArgumentSteps = 0
			state.InvalidArgumentRecorded = false
			state.ToolCorrectionExhausted = false
		}
		state.StepHadInvalidArguments = false
		state.StepHadEffectiveProgress = false
		maxSteps := agentservice.EffectiveMaxSteps(run.MaxSteps, s.cfg.MaxStepsDefault)
		if state.Step >= maxSteps {
			return preparedModelStep{}, &agentdto.BridgeModelResponse{
				ErrorCode: "step_limit_exceeded", Error: fmt.Sprintf("本轮最多执行 %d 步模型调用", maxSteps),
			}, nil
		}
		step = state.Step + 1
		state.Step = step
		state.InFlightStep = step
		state.Attempt = 1
	} else {
		if step <= 0 {
			step = state.Step
		}
		if state.Attempt <= 0 {
			state.Attempt = 1
		}
	}
	selection := decodeModelSelection(run.ModelSelectionJSON)
	if state.Model.RouteID == "" && state.Model.ModelKey == "" && state.Model.ChannelID == "" {
		resolved, resolveErr := s.ports.Media.Catalog.ResolveTextModel(ctx, run.UserID, selection, state.TriedRouteIDs)
		if resolveErr != nil {
			if !resuming {
				state.Step = step - 1
				state.InFlightStep = 0
			}
			errID := "err-" + uuid.NewString()[:8]
			s.logger.ErrorContext(ctx, "agent text model resolve failed",
				"error_id", errID,
				"run_id", runID,
				"user_id", run.UserID,
				"err", resolveErr.Error(),
			)
			return preparedModelStep{}, &agentdto.BridgeModelResponse{
				ErrorCode: "model_not_configured",
				Error:     fmt.Sprintf("当前模型暂不可用，请联系管理员处理（错误编号：%s）", errID),
			}, nil
		}
		state.Model = resolved
	}
	if state.UserThinkingLevel == "" {
		state.UserThinkingLevel = agentservice.ResolveThinkingLevel(state.ThinkingLevel, state.Model.ThinkingDefault, state.Model.ThinkingLevels, state.Model.SupportsThinking)
	}
	state.ThinkingLevel = state.UserThinkingLevel
	if !state.Model.SupportsNativeTools {
		errMsg := "当前文本模型协议不支持原生工具调用，请选择支持工具的模型"
		currentModel := state.Model
		userThinking := state.UserThinkingLevel
		thinking := state.ThinkingLevel
		latest, err := s.mutateStateFenced(ctx, fence, nil, func(st *runState) {
			st.Model = currentModel
			st.UserThinkingLevel = userThinking
			st.ThinkingLevel = thinking
			st.LastErrorCode = "model_tools_not_supported"
			st.LastErrorMessage = errMsg
			st.InFlightStep = 0
			st.Attempt = 0
		})
		if err != nil {
			return preparedModelStep{}, nil, err
		}
		state = latest
		return preparedModelStep{}, &agentdto.BridgeModelResponse{
			ErrorCode: "model_tools_not_supported", Error: errMsg, Retryable: false, ThinkingLevel: state.ThinkingLevel, RouteID: state.Model.RouteID,
		}, nil
	}
	// 每一模型步都按当前画布版本、最新 agentState 与会话工作记录重算系统提示与 Skill 路由；
	// 不能沿用 Run 启动时的旧 phase/摘要/计划/引用，也不能把上一轮批准当作新授权。
	project, projectErr := s.ports.Workspace.Canvas.GetProject(ctx, run.UserID, run.ProjectID)
	if projectErr != nil {
		return preparedModelStep{}, &agentdto.BridgeModelResponse{ErrorCode: "canvas_not_found", Error: "画布不存在或无权访问", Retryable: false}, nil
	}
	systemSectionsForStep := s.buildSystemPromptSections(ctx, run, state, project)
	systemSpans := prompting.PromptSectionSpans(systemSectionsForStep)
	systemPrompt := strings.TrimSpace(prompting.JoinPromptSections(systemSectionsForStep))
	currentModel := state.Model
	userThinking := state.UserThinkingLevel
	thinking := state.ThinkingLevel
	stepAttempt := state.Attempt
	latestStepState, err := s.mutateStateFenced(ctx, fence, nil, func(st *runState) {
		st.Suggestions = nil
		st.CompletedBatchActions = nil
		st.PendingPiMessageEndID = ""
		if !resuming {
			st.TextFence, st.ReasoningFence = false, false
			if st.Step > 0 && agentservice.ShouldResetConsecutiveInvalidArgumentSteps(st.StepHadInvalidArguments, st.StepHadEffectiveProgress) {
				st.InvalidArgumentSteps = 0
				st.InvalidArgumentRecorded = false
				st.ToolCorrectionExhausted = false
			}
			st.StepHadInvalidArguments = false
			st.StepHadEffectiveProgress = false
			st.Step = step
			st.InFlightStep = step
			st.Attempt = 1
		} else {
			st.Step = step
			st.InFlightStep = step
			st.Attempt = stepAttempt
		}
		st.Model = currentModel
		st.UserThinkingLevel = userThinking
		st.ThinkingLevel = thinking
		st.SystemPromptSections = systemSpans
	})
	if err != nil {
		return preparedModelStep{}, nil, err
	}
	state = latestStepState

	historyReceipts := s.toolReceiptsForRun(ctx, runID)
	convertedMessages, messageSources := prompting.ConvertPiMessagesSourced(req.Messages, state.UserPromptSections)
	repairedMessages, sourceMap := agentservice.RepairToolHistoryWithSourceMap(convertedMessages, historyReceipts)
	canonicalMessages := attachProviderContinuity(repairedMessages, state)
	canonicalSources := remapMessageSources(messageSources, sourceMap, len(canonicalMessages))
	canonicalMessages, canonicalSources = injectInspectedImagesWithSources(canonicalMessages, canonicalSources, state, state.Model.MaxImages)
	hasAnyProfile := false
	if runCtx, runCtxErr := getRunContext(ctx, s.store, runID); runCtxErr != nil {
		return preparedModelStep{}, &agentdto.BridgeModelResponse{ErrorCode: "run_context_unavailable", Error: "读取记忆上下文失败，请稍后重试"}, nil
	} else if runCtx != nil {
		ctxMsgs := memory.BuildRunContextMessages(runCtx.MemoryMode, runCtx.MemoryJSON, runCtx.WorkRecallJSON, runCtx.ProfileJSON)
		canonicalMessages, canonicalSources = prompting.InsertRunContextMessagesSourced(canonicalMessages, canonicalSources, ctxMsgs)
		hasAnyProfile = strings.TrimSpace(runCtx.ProfileJSON) != ""
	}
	if facts, e := s.workPrompt(ctx, run); e != nil {
		return preparedModelStep{}, nil, e
	} else {
		systemPrompt += facts
	}
	// 复用 Run 启动期在 BuildRunContext 中冻结的 CandidateCardsEnabled 开关，避免每个思考步重复查库与画布鉴权。
	enableCandidates := strings.TrimSpace(state.MemoryMode) != agentdto.AgentMemoryModeOff
	if enableCandidates && state.CandidateCardsEnabled != nil {
		enableCandidates = *state.CandidateCardsEnabled
	}
	systemPrompt += agentservice.BuildFinalTailPrompt(enableCandidates)
	tools := req.Tools
	if len(tools) == 0 {
		tools = openAIToolsFromSpecs(allowedToolSpecs)
	} else {
		tools = filterOpenAIToolsByDecision(tools, toolDecisions)
	}
	allowedStepToolCount := len(tools)
	usedToolNames := make(map[string]bool, len(historyReceipts))
	for _, receipt := range historyReceipts {
		if name := strings.TrimSpace(receipt.Name); name != "" {
			usedToolNames[name] = true
		}
	}
	permMode := ""
	if perm, permErr := s.store.Permission(ctx, run.UserID, run.ProjectID, run.ConversationID); permErr == nil {
		permMode = perm.Mode
	}
	var surfacePrompt strings.Builder
	surfacePrompt.WriteString(state.Prompt)
	for _, ref := range state.References {
		if ref.Title != "" {
			surfacePrompt.WriteByte(' ')
			surfacePrompt.WriteString(ref.Title)
		}
		if ref.Label != "" {
			surfacePrompt.WriteByte(' ')
			surfacePrompt.WriteString(ref.Label)
		}
	}
	for _, key := range []string{"phase", "brief", "goal", "approvedPlan", "summary"} {
		if raw, ok := state.AgentState[key].(string); ok && strings.TrimSpace(raw) != "" {
			surfacePrompt.WriteByte(' ')
			surfacePrompt.WriteString(raw)
		}
	}
	hasActiveBatch := usedToolNames["generate_media_batch"]
	if !hasActiveBatch && run != nil {
		if active, batchErr := s.store.HasActiveMediaBatchForConversation(ctx, run.UserID, run.ProjectID, run.ConversationID); batchErr == nil {
			hasActiveBatch = active
		}
	}
	surfaceSignals := toolgate.BuildSurfaceSignalsFromCanvas(
		project.Nodes,
		project.Connections,
		permMode,
		surfacePrompt.String(),
		piMessagesContainImages(req.Messages),
		hasActiveBatch,
		len(state.ActiveTaskIDs) > 0,
		hasAnyProfile,
		usedToolNames,
	)
	tools = toolgate.SelectStepTools(tools, surfaceSignals)
	consumedHideRead := false
	if state.HideReadToolsForNextStep {
		tools = filterReadOnlyTools(tools)
		systemPrompt += "\n\n【只读工具本轮已隐藏】当前上下文已足够，请直接执行写入/生成或向用户说明，不要重复读取。"
		consumedHideRead = true
	}
	// 记录本轮实际暴露给模型的工具名，参数错误回执只允许携带这些工具的完整参数契约。
	exposedSchemas := toolgate.ExposedToolSchemas(tools)
	exposedToolNames := toolgate.OpenAIToolNames(tools)
	// 发往上游 LLM 前对工具描述与冗余参数说明做引擎态瘦身，降低 Token 占用而不影响参数纠偏契约。
	tools = toolgate.SlimStepTools(tools)
	// 视觉能力不支持时不得默默丢图后声称已读图（涵盖原始用户附图与 canvas_inspect_image 交付图）。
	if !state.Model.SupportsImages && (piMessagesContainImages(req.Messages) || mediainspect.CanonicalMessagesContainImages(canonicalMessages)) {
		visionErrMsg := "当前文本模型不支持图片输入，请切换支持视觉的模型或仅使用文本/节点元数据"
		latest, err := s.mutateStateFenced(ctx, fence, nil, func(st *runState) {
			if consumedHideRead {
				st.HideReadToolsForNextStep = false
			}
			st.ExposedToolNames = exposedToolNames
			st.LastErrorCode = "vision_not_supported"
			st.LastErrorMessage = visionErrMsg
			if !resuming {
				st.Step = step - 1
			}
			st.InFlightStep = 0
			st.Attempt = 0
		})
		if err != nil {
			return preparedModelStep{}, nil, err
		}
		state = latest
		return preparedModelStep{}, &agentdto.BridgeModelResponse{
			ErrorCode: "vision_not_supported", Error: visionErrMsg, Retryable: false, ThinkingLevel: state.ThinkingLevel, RouteID: state.Model.RouteID,
		}, nil
	}
	systemSections := promptSectionsFromSpans(systemPrompt, state.SystemPromptSections)
	s.logger.Debug("agent tool policy applied to model step", "run_id", runID, "step", step, "policy_revision", toolPolicy.Revision, "allowed_tool_count", allowedStepToolCount, "enabled_tool_count", len(tools))
	return preparedModelStep{
		run:               run,
		state:             state,
		step:              step,
		resuming:          resuming,
		selection:         selection,
		toolPolicy:        toolPolicy,
		toolDecisions:     toolDecisions,
		systemPrompt:      systemPrompt,
		systemSections:    systemSections,
		canonicalMessages: canonicalMessages,
		canonicalSources:  canonicalSources,
		exposedSchemas:    exposedSchemas,
		exposedToolNames:  exposedToolNames,
		tools:             tools,
		consumedHideRead:  consumedHideRead,
		enableCandidates:  enableCandidates,
	}, nil, nil
}

// commitModelStepSuccess 完成成功模型步的工具批次检查、预写失败回执、事务内状态/事件原子提交与用量事件发布。
func (s *Service) commitModelStepSuccess(
	ctx context.Context,
	fence agentdto.RunLeaseFence,
	prep preparedModelStep,
	run *agentdto.AgentRun,
	state *runState,
	attempt int,
	thinkingLevel string,
	estimate agentservice.ContextUsageEstimate,
	trustedEstimate bool,
	streamAttempt *modelStreamAttempt,
	result agentdto.ModelStepResult,
	marked bool,
	tail string,
) (agentdto.BridgeModelResponse, error) {
	runID := fence.RunID
	step := prep.step
	var plan toolgate.BatchPlan
	if len(result.ToolCalls) > 0 {
		// 先在执行前完成整步结构检查：无效/重复 ID、无效工具名、批次或整体参数超限时整步拒绝，零工具副作用。
		plan = toolgate.PlanModelToolBatch(result.ToolCalls, prep.toolDecisions)
		if plan.Structural != nil {
			latest, err := s.mutateStateFenced(ctx, fence, nil, func(st *runState) {
				st.LastErrorCode = plan.Structural.Code
				st.LastErrorMessage = plan.Structural.Message
				st.Suggestions = nil
				st.FinalText = ""
				st.ActiveMessageID = ""
				st.ActiveMessageStarted = false
				st.PendingPiMessageEndID = ""
				st.TextFence, st.ReasoningFence = false, false
				st.Attempt = 0
				st.InFlightStep = 0
			})
			if err != nil {
				return agentdto.BridgeModelResponse{}, err
			}
			state = latest
			s.publishModelExecutionOutcome(ctx, runID, fence.LeaseOwner, fence.LeaseEpoch, step, attempt, state.Model, estimate, trustedEstimate, result)
			return agentdto.BridgeModelResponse{
				ErrorCode: plan.Structural.Code, Error: plan.Structural.Message, Retryable: false,
				TaskID: result.TaskID, TaskFacts: result.TaskFacts, Billing: result.Billing,
				ThinkingLevel: thinkingLevel, RouteID: state.Model.RouteID,
			}, nil
		}
		// 先持久化参数错误/策略拒绝回执，再交付 Pi 与事件投影；合法兄弟调用随后照常执行一次。
		if preErr := s.prewriteModelToolBatchFailures(ctx, fence, run, result.ToolCalls, plan, prep.exposedSchemas); preErr != nil {
			return agentdto.BridgeModelResponse{}, preErr
		}
		if freshRun, freshState, loadErr := s.loadActiveRunFenced(ctx, fence); loadErr != nil {
			if errors.Is(loadErr, ErrStaleLease) {
				return agentdto.BridgeModelResponse{}, loadErr
			}
		} else if freshRun != nil && freshState != nil {
			state = freshState
		}
		if state.ToolCorrectionExhausted {
			// 连续超过 3 批含参数问题：停止自动纠偏并明确报告，本批不交付执行（零工具副作用）。
			latest, err := s.mutateStateFenced(ctx, fence, nil, func(st *runState) {
				st.LastErrorCode = "tool_arguments_correction_exhausted"
				st.LastErrorMessage = toolCorrectionExhaustedMessage
				st.Suggestions = nil
				st.FinalText = ""
				st.ActiveMessageID = ""
				st.ActiveMessageStarted = false
				st.PendingPiMessageEndID = ""
				st.TextFence, st.ReasoningFence = false, false
				st.Attempt = 0
				st.InFlightStep = 0
			})
			if err != nil {
				return agentdto.BridgeModelResponse{}, err
			}
			state = latest
			s.publishModelExecutionOutcome(ctx, runID, fence.LeaseOwner, fence.LeaseEpoch, step, attempt, state.Model, estimate, trustedEstimate, result)
			return agentdto.BridgeModelResponse{
				ErrorCode: "tool_arguments_correction_exhausted", Error: toolCorrectionExhaustedMessage, Retryable: false,
				TaskID: result.TaskID, TaskFacts: result.TaskFacts, Billing: result.Billing,
				ThinkingLevel: thinkingLevel, RouteID: state.Model.RouteID,
			}, nil
		}
	}
	var nextSuggestions []string
	var nextFinalText string
	hasFinal := marked && len(result.ToolCalls) == 0 && result.Text != ""
	if hasFinal {
		var candidateDrafts []agentdto.MemoryCandidateDraft
		nextSuggestions, candidateDrafts = s.extractStepTail(ctx, run, state, tail, prep.tools, prep.enableCandidates)
		nextFinalText = result.Text
		if len(candidateDrafts) > 0 && s.memory != nil && run != nil {
			if _, stageErr := s.memory.StageCandidates(ctx, run.UserID, run.ProjectID, run.ConversationID, run.ID, candidateDrafts); stageErr != nil {
				s.logger.Warn("stage agent memory candidates failed", "run_id", runID, "err", stageErr)
			}
		}
	}
	finalModel := state.Model
	hasMessageContent := result.Text != "" || result.Reasoning != ""
	streamMessageID := streamAttempt.activeMessageID()
	_, latest, txErr := s.withFencedRunStateTx(ctx, fence, func(tx *repository.Store, dbRun *agentdto.AgentRun, st *runState, emit func(string, any) error) (map[string]any, error) {
		if hasFinal {
			st.Suggestions = nextSuggestions
			st.FinalText = nextFinalText
		} else {
			st.Suggestions = nil
			if result.Text != "" {
				st.FinalText = result.Text
			}
		}
		if hasMessageContent || st.ActiveMessageStarted {
			messageID := kernel.FirstNonEmpty(st.ActiveMessageID, streamMessageID)
			if messageID == "" {
				messageID = uuid.NewString()
			}
			if !st.ActiveMessageStarted {
				if err := emit(agentdto.EventMessageStart, agentdto.MessageStartPayload{MessageID: messageID, Role: "assistant"}); err != nil {
					return nil, err
				}
			}
			if err := emit(agentdto.EventMessageEnd, agentdto.MessageEndPayload{
				MessageID: messageID, Text: result.Text, Reasoning: result.Reasoning,
			}); err != nil {
				return nil, err
			}
			st.ActiveMessageID = ""
			st.ActiveMessageStarted = false
			st.PendingPiMessageEndID = messageID
		} else {
			st.PendingPiMessageEndID = ""
		}
		st.TextFence, st.ReasoningFence = false, false
		st.Attempt = 0
		st.InFlightStep = 0
		st.Model = finalModel
		st.RouteID = finalModel.RouteID
		st.LastErrorCode = ""
		st.LastErrorMessage = ""
		st.TriedRouteIDs = nil
		st.DeliveredImageBatches = mediainspect.ArchivePendingImageInspections(st.DeliveredImageBatches, st.PendingImageInspections, step)
		st.PendingImageInspections = nil
		recordProviderContinuity(st, step, result)
		if len(result.TaskFacts) > 0 || len(result.Billing) > 0 {
			if err := emit(agentdto.EventTaskFacts, map[string]any{
				"step": step, "taskId": result.TaskID, "taskFacts": result.TaskFacts, "billing": result.Billing,
			}); err != nil {
				return nil, err
			}
		}
		return nil, nil
	})
	if txErr != nil {
		return agentdto.BridgeModelResponse{}, txErr
	}
	state = latest
	s.publishModelExecutionOutcome(ctx, runID, fence.LeaseOwner, fence.LeaseEpoch, step, attempt, state.Model, estimate, trustedEstimate, result)
	return agentdto.BridgeModelResponse{
		Text: result.Text, Reasoning: result.Reasoning,
		ToolCalls: convertToolCallsWithPlan(result.ToolCalls, plan), ResponseItems: result.ResponseItems,
		Usage: result.Usage, TaskID: result.TaskID, TaskFacts: result.TaskFacts, Billing: result.Billing,
		ThinkingLevel: thinkingLevel, RouteID: state.Model.RouteID,
	}, nil
}

// handleModelStepFailure 处理单次模型步失败：不可重试或达上限时收敛终态，否则记录已试路由、按根因决定降级 thinking 与放宽输出预算、发 model_retry 并执行指数退避。
func (s *Service) handleModelStepFailure(
	ctx context.Context,
	fence agentdto.RunLeaseFence,
	step int,
	attempt int,
	thinkingLevel string,
	streamAttempt *modelStreamAttempt,
	state *runState,
	result agentdto.ModelStepResult,
) (*runState, bool, bool, string, *agentdto.BridgeModelResponse, error) {
	runID := fence.RunID
	budgetStop := isBudgetStopCode(result.ErrorCode)
	budgetStopMsg := kernel.FirstNonEmpty(result.Error, result.ErrorCode)
	// 已发往上游或账单状态不明（uncertain）/TaskFacts 禁止重试时，严禁换幂等键进入下一轮循环重发。
	factsAllowRetry := modelStepTaskFactsAllowRetry(result.TaskFacts, result.Billing)
	retryable := !budgetStop && factsAllowRetry && agentservice.RetryableModelError(result.ErrorCode, result.Retryable, result.Error)
	if !retryable || attempt >= maxModelStepAttempts {
		errCode := kernel.FirstNonEmpty(result.ErrorCode, "model_step_failed")
		latest, err := s.mutateStateFenced(ctx, fence, nil, func(st *runState) {
			if budgetStop {
				st.BudgetStoppedCode = result.ErrorCode
				st.BudgetStoppedMessage = budgetStopMsg
			}
			st.LastErrorCode = errCode
			st.LastErrorMessage = result.Error
			st.ActiveMessageID = ""
			st.ActiveMessageStarted = false
			st.PendingPiMessageEndID = ""
			st.TextFence, st.ReasoningFence = false, false
			st.InFlightStep = 0
		})
		if err != nil {
			return state, false, false, "", nil, err
		}
		state = latest
		if budgetStop {
			// 步中预算耗尽时同步收敛所有同 Run 待审批媒体卡，避免残留无限等待卡（P2-14）。
			_ = s.markRunBudgetStopped(ctx, fence, result.ErrorCode, budgetStopMsg)
		}
		if _, err := s.appendPureUsageEvent(ctx, runID, fence.LeaseOwner, fence.LeaseEpoch, agentservice.NewModelInputInvalidated(step, attempt, "submission_failed")); errors.Is(err, ErrStaleLease) {
			return state, false, false, "", nil, err
		}
		return state, false, false, "", &agentdto.BridgeModelResponse{
			ErrorCode: errCode, Error: result.Error,
			Retryable: retryable, TaskID: result.TaskID, TaskFacts: result.TaskFacts, Billing: result.Billing,
			ThinkingLevel: thinkingLevel, RouteID: state.Model.RouteID,
		}, nil
	}

	// 记录已试逻辑路由，下一次尝试可切换同逻辑模型备用线路。
	failedRouteID := state.Model.RouteID
	nextThinking := state.UserThinkingLevel
	retryPolicy := agentservice.ClassifyModelRetryPolicy(result.ErrorCode, result.Error, thinkingLevel)
	overrideOffNext := retryPolicy.DowngradeThinking
	boostOutputNext := retryPolicy.BoostOutputBudget
	if overrideOffNext {
		nextThinking = "off"
		latest, err := s.emitFencedStateEvent(ctx, fence, agentdto.EventThinkingAdjusted, agentdto.ThinkingAdjustedPayload{
			From: thinkingLevel, To: "off", Reason: kernel.FirstNonEmpty(retryPolicy.Reason, result.ErrorCode, "empty_output_or_timeout"), Attempt: attempt,
		}, nil, func(st *runState) {
			if failedRouteID != "" && !containsString(st.TriedRouteIDs, failedRouteID) {
				st.TriedRouteIDs = append(st.TriedRouteIDs, failedRouteID)
			}
		})
		if err != nil {
			return state, false, false, failedRouteID, nil, err
		}
		state = latest
	}
	// 从内存流状态读取丢弃字数并附带 messageId 发 model_retry，供前端清空当前消息临时流式缓冲。
	discardTextRunes, discardReasoningRunes := streamAttempt.runes()
	streamMessageID := streamAttempt.activeMessageID()
	_, latestRetryState, err := s.withFencedRunStateTx(ctx, fence, func(_ *repository.Store, _ *agentdto.AgentRun, st *runState, emit func(string, any) error) (map[string]any, error) {
		if failedRouteID != "" && !containsString(st.TriedRouteIDs, failedRouteID) {
			st.TriedRouteIDs = append(st.TriedRouteIDs, failedRouteID)
		}
		retryMessageID := kernel.FirstNonEmpty(st.ActiveMessageID, streamMessageID)
		st.TextFence, st.ReasoningFence = false, false
		st.PendingPiMessageEndID = ""
		if err := emit(agentdto.EventModelRetry, agentdto.ModelRetryPayload{
			Attempt: attempt, Step: step, MessageID: retryMessageID, ErrorCode: result.ErrorCode, Message: result.Error,
			RouteID: failedRouteID, ThinkingLevel: nextThinking, BoostOutputBudget: boostOutputNext,
			DiscardTextRunes: discardTextRunes, DiscardReasoningRunes: discardReasoningRunes,
		}); err != nil {
			return nil, err
		}
		return nil, nil
	})
	if err != nil {
		return state, overrideOffNext, boostOutputNext, failedRouteID, nil, err
	}
	state = latestRetryState
	// 指数退避：200ms / 400ms。
	backoff := time.Duration(200*(1<<(attempt-1))) * time.Millisecond
	backoffTimer := time.NewTimer(backoff)
	select {
	case <-ctx.Done():
		backoffTimer.Stop()
		return state, overrideOffNext, boostOutputNext, failedRouteID, &agentdto.BridgeModelResponse{ErrorCode: "aborted", Error: ctx.Err().Error()}, nil
	case <-backoffTimer.C:
	}
	return state, overrideOffNext, boostOutputNext, failedRouteID, nil, nil
}
