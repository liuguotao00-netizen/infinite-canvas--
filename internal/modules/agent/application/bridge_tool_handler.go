package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"mfncanvas/internal/modules/agent/application/payment"
	"mfncanvas/internal/modules/agent/application/toolgate"
	"mfncanvas/internal/modules/agent/application/tools"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
)

// HandleTool 处理 Bridge /tool：严格绑定不可变 RunLeaseFence，鉴权后校验白名单、callId 幂等 replay、结构化校验/纠正、执行工具并经统一写入器落终态。
func (s *Service) HandleTool(ctx context.Context, fence agentdto.RunLeaseFence, req agentdto.BridgeToolRequest) (agentdto.BridgeToolResponse, error) {
	started := time.Now()
	resultLabel := "error"
	defer func() { s.recordBridgeDuration("tool", resultLabel, started) }()
	if !fence.Valid() {
		return agentdto.BridgeToolResponse{}, ErrStaleLease
	}
	if req.RunID != "" && req.RunID != fence.RunID {
		return agentdto.BridgeToolResponse{}, ErrStaleLease
	}
	if req.ProtocolVersion != agentdto.BridgeProtocolVersion {
		resultLabel = "protocol_error"
		return toolResponseFromResult(agentservice.ToolErrorResult("protocol_version_mismatch", "Bridge 协议版本不一致", agentdto.ErrorClassInvalidArguments, agentdto.RequiredActionReportToUser), false), nil
	}
	runID := fence.RunID
	name := strings.TrimSpace(req.Name)
	callID := strings.TrimSpace(req.CallID)
	if callID == "" {
		callID = uuid.NewString()
	}
	if !agentservice.IsAllowedTool(name) {
		resultLabel = "rejected"
		result := agentservice.ToolErrorResult("unsupported_tool", "模型返回了不允许的工具 "+name, agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		s.recordToolCallMetric("rejected", name)
		return toolResponseFromResult(result, false), nil
	}
	run, state, err := s.loadActiveRunFenced(ctx, fence)
	if err != nil {
		if errors.Is(err, ErrRunClosed) {
			resultLabel = "rejected"
			return toolResponseFromResult(runClosedResult(), false), nil
		}
		return agentdto.BridgeToolResponse{}, err
	}
	active, guardErr := s.accountActive(ctx, run.UserID)
	if guardErr != nil {
		return agentdto.BridgeToolResponse{}, guardErr
	}
	if !active {
		_ = s.cancelRunForDisabledAccount(ctx, run.ID)
		resultLabel = "rejected"
		s.recordToolCallMetric(accountDisabledCode, name)
		return accountDisabledToolResponse(), nil
	}
	if s.registry == nil {
		return agentdto.BridgeToolResponse{}, errors.New("工具注册表未初始化")
	}
	if s.ports.Workspace.Canvas == nil {
		return agentdto.BridgeToolResponse{}, errors.New("画布能力未配置")
	}
	accessSnapshot, accessErr := s.ports.Workspace.Canvas.GetProject(ctx, run.UserID, run.ProjectID)
	if accessErr != nil {
		resultLabel = "rejected"
		return toolResponseFromResult(classifyCanvasAccessError(ctx, accessErr), false), nil
	}
	if accessSnapshot.ID != run.ProjectID || run.UserID == "" || run.ProjectID == "" {
		result := agentservice.ToolErrorResult("canvas_not_found", "画布不存在或无权访问", agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		return toolResponseFromResult(result, false), nil
	}
	canonical, supplied, malformed, malformedKind := toolgate.BridgeRequestCanonical(req.Arguments, req.ArgumentsError, req.ArgumentsDigest)
	existing, found, lookupErr := s.store.GetToolCall(ctx, runID, callID)
	if lookupErr != nil {
		return agentdto.BridgeToolResponse{}, lookupErr
	}
	if found && existing != nil {
		resp, handled, handleErr := s.existingToolCallResponse(ctx, existing, name, canonical, fence)
		if handled || handleErr != nil {
			resultLabel = "replayed"
			return resp, handleErr
		}
	}
	record, created, startErr := s.startToolCallTx(ctx, fence, callID, name, canonical)
	if startErr != nil {
		if errors.Is(startErr, ErrStaleLease) {
			resultLabel = "rejected"
			return agentdto.BridgeToolResponse{}, startErr
		}
		if errors.Is(startErr, ErrRunClosed) {
			resultLabel = "rejected"
			return toolResponseFromResult(runClosedResult(), false), nil
		}
		return agentdto.BridgeToolResponse{}, startErr
	}
	if !created {
		resp, handled, handleErr := s.existingToolCallResponse(ctx, record, name, canonical, fence)
		if handled || handleErr != nil {
			resultLabel = "replayed"
			return resp, handleErr
		}
		result := agentservice.ToolErrorResult("tool_call_in_progress", "该工具调用正在执行", agentdto.ErrorClassStateConflict, agentdto.RequiredActionRetry)
		return toolResponseFromResult(result, false), nil
	}
	resultLabel = "failed"
	// 平台策略与运行条件。
	policy, policyErr := s.loadToolPolicy(ctx, runID, run.UserID, "tool")
	if policyErr != nil {
		s.metricsIncAgentTool("rejected", name)
		s.metricsIncToolPolicyRejection(name, toolRejectReasonPolicyUnavailable)
		result := agentservice.ToolErrorResult("tool_policy_unavailable", "工具配置暂不可用，请稍后重试", agentdto.ErrorClassStateConflict, agentdto.RequiredActionRetry)
		result["retryable"] = true
		return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
	}
	allowedDefinitions, decisions := evaluateTools(toolRuntimeContext(state), policy)
	exposed := toolgate.ExposedSchemasForRun(state.ExposedToolNames, allowedDefinitions)
	disabledSet := toolgate.DisabledSet(policy)
	decision, knownTool := decisions[name]
	if !knownTool {
		result := agentservice.ToolErrorResult("unsupported_tool", "模型返回了不允许的工具 "+name, agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
	}
	if !decision.Allowed {
		s.metricsIncAgentTool("rejected", name)
		s.metricsIncToolPolicyRejection(name, decision.Reason)
		s.logger.Info("agent tool call rejected by policy", "run_id", runID, "user_id", run.UserID, "tool", name, "reason", decision.Reason, "policy_revision", policy.Revision)
		if decision.Reason == toolRejectReasonDisabled {
			result := agentservice.ToolErrorResult("tool_disabled", "该工具已被管理员禁用", agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
			return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
		}
		message := "该工具当前运行条件未满足"
		if labels := toolConditionLabelText(decision.Conditions); labels != "" {
			message += "：" + labels
		}
		result := agentservice.ToolErrorResult("tool_unavailable", message, agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
	}
	permission, permissionErr := s.store.Permission(ctx, run.UserID, run.ProjectID, run.ConversationID)
	if permissionErr != nil {
		return agentdto.BridgeToolResponse{}, permissionErr
	}
	if agentservice.IsWriteTool(name) || name == "memory_update" {
		if permission.Mode == "read_only" {
			result := agentservice.ToolErrorResult("read_only", "当前会话只读", agentdto.ErrorClassPermissionViolation, agentdto.RequiredActionAskUser)
			return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
		}
		pending, e := s.store.HasPending(ctx, run.UserID, runID)
		if e != nil {
			return agentdto.BridgeToolResponse{}, e
		}
		if pending {
			result := map[string]any{
				"ok": false, "code": agentdto.ToolDeferredApprovalDeferred, "deferred": true,
				"deferredCode": agentdto.ToolDeferredApprovalDeferred,
				"message":      "请先处理待审批操作", "requiredAction": agentdto.RequiredActionResend,
			}
			if len(state.CompletedBatchActions) > 0 {
				result["completedActions"] = state.CompletedBatchActions
			}
			actual, _, writeErr := s.writeToolTerminal(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, callID, name, result, nil)
			if writeErr != nil {
				return agentdto.BridgeToolResponse{}, writeErr
			}
			resultLabel = "deferred"
			s.recordToolCallMetric(agentdto.ToolStatusDeferred, name)
			return toolResponseFromResult(actual, false), nil
		}
	}
	if name == "apply_canvas_batch" {
		if rej := toolgate.CheckBatchChildren(supplied, disabledSet); rej != nil {
			return s.finishToolFailureResult(ctx, fence, callID, name, rej.ToResult(name, callID), nil)
		}
		for _, childTool := range toolgate.ExtractBatchChildTools(supplied) {
			if e := s.checkWorkDependencies(ctx, run.UserID, run.ProjectID, run.ConversationID, childTool, ""); e != nil {
				result := agentservice.ToolErrorResult("step_blocked", e.Error(), agentdto.ErrorClassStateConflict, agentdto.RequiredActionReview)
				return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
			}
		}
	}
	if agentservice.IsWriteTool(name) {
		if e := s.checkWorkDependencies(ctx, run.UserID, run.ProjectID, run.ConversationID, name, stringValue(supplied["nodeId"])); e != nil {
			result := agentservice.ToolErrorResult("step_blocked", e.Error(), agentdto.ErrorClassStateConflict, agentdto.RequiredActionReview)
			return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
		}
	}
	args := supplied
	if malformed {
		result := toolgate.ParameterReceipt(name, callID, toolgate.MalformedArgumentsIssue(malformedKind), exposed)
		return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
	}
	if len(req.Arguments) > agentservice.MaxToolArgumentBytes {
		result := toolgate.ParameterReceipt(name, callID, toolgate.MalformedArgumentsIssue("too_long"), exposed)
		return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
	}
	if validationErr := tools.ValidateArgumentsAt(name, args, ""); validationErr != nil {
		result := toolgate.ValidateToolResultReceipt(name, callID, validationErr.Result("invalid_arguments"), exposed)
		return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
	}
	toolCtx, cancelTool := s.toolExecutionContext(ctx)
	defer cancelTool()
	execCtx := &tools.ExecContext{
		Ctx: toolCtx, UserID: run.UserID, RunID: runID, ConversationID: run.ConversationID, ProjectID: run.ProjectID,
		CallID: callID, Selection: decodeModelSelection(run.ModelSelectionJSON),
		AgentState: state.AgentState, SkillPool: state.SkillPool,
		AgentTurnID: run.AgentTurnID, MaxCredits: run.MaxCredits, MaxSteps: run.MaxSteps,
		MaxGenerationTasks: run.MaxGenerationTasks, MaxVideoSeconds: run.MaxVideoSeconds,
		SelectedNodeIDs: state.SelectedNodeIDs,
		MemoryMode:      state.MemoryMode,
		MediaBudget: &agentservice.MediaBudget{
			MaxTasks: run.MaxGenerationTasks, MaxVideoSeconds: run.MaxVideoSeconds,
			UsedTasks: state.GeneratedMediaTasks, UsedVideoSecs: state.GeneratedVideoSecs,
		},
		Model:              state.Model,
		PendingImageCount:  len(state.PendingImageInspections),
		ImageInspectCalls:  state.ImageInspectCalls,
		ImageInspectCounts: state.ImageInspectCounts,
		DisabledTools:      disabledSet,
	}
	var stagedImages []agentdto.StagedImageInspection
	execCtx.OnStageInspectedImages = func(items []agentdto.StagedImageInspection) {
		stagedImages = append(stagedImages, items...)
	}
	profileJSON := ""
	if runCtx, runCtxErr := s.getRunContext(ctx, runID); runCtxErr == nil && runCtx != nil {
		profileJSON = runCtx.ProfileJSON
		execCtx.ProfileJSON = profileJSON
		if strings.TrimSpace(execCtx.MemoryMode) == "" {
			execCtx.MemoryMode = runCtx.MemoryMode
		}
	}
	if strings.TrimSpace(execCtx.MemoryMode) == "" {
		execCtx.MemoryMode = agentdto.AgentMemoryModeAuto
	}
	var agentStateChanged bool
	var updatedAgentState map[string]any
	var canvasChanged *agentdto.CanvasChangedPayload
	execCtx.OnStateChange = func(next map[string]any) error {
		state.AgentState = next
		updatedAgentState = next
		agentStateChanged = true
		return nil
	}
	var taskTrackMu sync.Mutex
	var createdTaskIDs []string
	var taskTrackErr error
	execCtx.OnTaskCreated = func(taskID string) {
		taskID = strings.TrimSpace(taskID)
		if taskID == "" {
			return
		}
		_, _, trackErr := s.withFencedRunStateTx(ctx, fence, func(_ *repository.Store, _ *agentdto.AgentRun, st *runState, _ func(string, any) error) (map[string]any, error) {
			projected := appendActiveTaskID(st, taskID)
			return map[string]any{"active_task_id": projected}, nil
		})
		taskTrackMu.Lock()
		if trackErr != nil {
			s.logger.Warn("track active media task failed", "run_id", fence.RunID, "call_id", callID, "task_id", taskID, "err", trackErr)
			if taskTrackErr == nil {
				taskTrackErr = trackErr
			}
		} else {
			createdTaskIDs = append(createdTaskIDs, taskID)
		}
		taskTrackMu.Unlock()
	}
	execCtx.OnCanvasChanged = func(revision, baseRevision int64, mutationID string, nodeIDs []string, operations []map[string]any) {
		canvasChanged = &agentdto.CanvasChangedPayload{
			ProjectID: run.ProjectID, Revision: revision, BaseRevision: baseRevision, MutationID: mutationID,
			Source: "agent", NodeIDs: nodeIDs, Operations: operations,
		}
	}
	if name == "memory_update" {
		return s.handleMemoryUpdateTool(ctx, fence, run, callID, args, execCtx.MemoryMode, profileJSON, state, s.readCacheForRun(runID))
	}
	if name == "generate_media_batch" {
		return s.executeMediaBatchTool(ctx, fence, run, callID, args, permission, policy.Revision)
	}
	if name == "media_batch_control" {
		return s.executeMediaBatchControlTool(ctx, fence, run, callID, args)
	}
	var staged *dtoActionCardAlias
	var proposal *payment.MediaProposal
	if agentservice.IsMediaTool(name) {
		proposal = &payment.MediaProposal{Args: args, Selection: execCtx.Selection, Turn: execCtx.AgentTurnID}
	}
	var waitApproval bool
	var stagedWaiting *agentmodel.WaitingCall
	// 严禁为媒体工具绑定 stageCanvas，防止 alreadyBound 竞态穿透普通审批写入永久 loading 僵尸节点（P1-4）。
	if agentservice.IsWriteTool(name) && !agentservice.IsMediaTool(name) {
		var batchTools []string
		if name == "apply_canvas_batch" {
			batchTools = toolgate.ExtractBatchChildTools(args)
		}
		execCtx.Preview = func(revision int64, ops []map[string]any, details map[string]any) error {
			card, waiting, needApproval, e := s.stageCanvas(ctx, fence, run, callID, name, policy.Revision, revision, ops, details, permission.Version, batchTools)
			if e == nil {
				staged = &card
				waitApproval = needApproval
				if needApproval && waiting != nil {
					stagedWaiting = waiting
				}
			}
			return e
		}
	}
	var result map[string]any
	var terminate bool
	var execErr error
	pendingHandled := false
	cachedRead := false
	readCache := s.readCacheForRun(runID)
	cacheArgs := map[string]any{"revision": accessSnapshot.Revision, "policy": policy.Revision, "user": run.UserID, "project": run.ProjectID, "arguments": args}
	cacheable := agentservice.CanvasReadCacheable(name) && accessSnapshot.Revision > 0
	if agentservice.IsPrepareTool(name) && accessSnapshot.Revision > 0 {
		execCtx.ReadSnapshot = &accessSnapshot
	}
	if cacheable {
		execCtx.ReadSnapshot = &accessSnapshot
		if cached, ok := readCache.Replay(name, cacheArgs); ok {
			result = cached
			cachedRead = true
		}
	}
	if name == "present_choices" {
		result, terminate, pendingHandled, execErr = s.executePresentChoicesTool(ctx, fence, run, callID, args)
	} else if !cachedRead {
		alreadyBound := false
		if proposal != nil {
			for _, node := range accessSnapshot.Nodes {
				if stringValue(node["id"]) == stringValue(args["nodeId"]) {
					meta, _ := node["metadata"].(map[string]any)
					alreadyBound = meta["status"] == "loading" || (meta["status"] == "success" && (stringValue(meta["content"]) != "" || stringValue(meta["assetId"]) != ""))
				}
			}
			if alreadyBound {
				execCtx.ReadOnlyReuseOnly = true
			}
		}
		switch {
		case name == "set_agent_state" && args["steps"] != nil:
			raw, _ := json.Marshal(args)
			var input struct {
				Steps   []agentdto.WorkStep `json:"steps"`
				Version int64               `json:"workVersion"`
			}
			if e := json.Unmarshal(raw, &input); e != nil {
				execErr = e
				break
			}
			snapshot, e := s.conversationWork(ctx, run.UserID, agentdto.WorkRequest{
				Project: run.ProjectID, Conversation: run.ConversationID, Steps: input.Steps, Version: input.Version,
			}, "propose", nil)
			if e != nil {
				execErr = e
				break
			}
			stateResult, stateTerminate, stateErr := s.registry.Execute(execCtx, name, args)
			if stateErr != nil {
				execErr = stateErr
				break
			}
			if stateResult == nil {
				stateResult = map[string]any{"ok": true}
			}
			stateResult["workVersion"] = snapshot.Version
			result = stateResult
			terminate = stateTerminate
		case proposal != nil && !alreadyBound && run.MaxGenerationTasks > 0 && state.GeneratedMediaTasks >= run.MaxGenerationTasks:
			result = agentservice.ToolErrorResult("generation_budget_exceeded", "本轮任务预算已用完", agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		case proposal != nil && !alreadyBound:
			outcome := s.executeMediaProposalTool(ctx, fence, run, state, callID, name, policy.Revision, accessSnapshot.Revision, permission.Version, *proposal)
			if outcome.early {
				if outcome.earlyLabel != "" {
					resultLabel = outcome.earlyLabel
				}
				return outcome.earlyResp, outcome.earlyErr
			}
			result, terminate, pendingHandled, execErr = outcome.result, outcome.terminate, outcome.pendingHandled, outcome.execErr
		default:
			result, terminate, execErr = s.registry.Execute(execCtx, name, args)
		}
	}
	if errors.Is(execErr, ErrStaleLease) {
		return agentdto.BridgeToolResponse{}, execErr
	}
	taskTrackMu.Lock()
	capturedTrackErr := taskTrackErr
	trackedTasks := append([]string(nil), createdTaskIDs...)
	taskTrackMu.Unlock()
	if errors.Is(capturedTrackErr, ErrStaleLease) {
		return agentdto.BridgeToolResponse{}, ErrStaleLease
	}
	clearTrackedTasks := func() error {
		if len(trackedTasks) == 0 {
			return nil
		}
		_, _, clearErr := s.withFencedRunStateTx(ctx, fence, func(_ *repository.Store, _ *agentdto.AgentRun, st *runState, _ func(string, any) error) (map[string]any, error) {
			projected := removeActiveTaskIDs(st, trackedTasks)
			return map[string]any{"active_task_id": projected}, nil
		})
		if clearErr != nil && !errors.Is(clearErr, ErrRunClosed) {
			s.logger.Warn("clear active media tasks failed", "run_id", fence.RunID, "call_id", callID, "tasks", trackedTasks, "err", clearErr)
			return clearErr
		}
		return nil
	}
	if waitApproval && staged != nil && execErr == nil && !pendingHandled {
		// 预览阶段已登记审批等待并发出 tool_pending(waiting_approval)+waiting_call；
		// 此处必须沿用同一等待回执停驻，禁止把结果改写为 needs_review 覆盖等待事件。
		result = pendingToolResult(agentdto.ToolPendingWaitingApproval, "待用户确认，尚未执行", map[string]any{
			"waitingCallId": waitingIDOf(stagedWaiting), "approvalId": staged.Approval.ID, "intentId": staged.Intent.ID,
			"formId": staged.Approval.ID, "formVersion": staged.Intent.Version, "version": staged.Intent.Version, "kind": "approval",
		})
		terminate = true
		pendingHandled = true
	}
	if pendingHandled {
		resultLabel = "pending"
		s.recordToolCallMetric(agentdto.ToolStatusPending, name)
		if s.metrics != nil && s.metrics.AgentToolOutcomes != nil {
			s.metrics.AgentToolOutcomes.WithLabelValues(agentdto.ToolStatusPending).Inc()
		}
		return toolResponseFromResult(result, terminate), nil
	}
	if staged != nil && !waitApproval && execErr == nil {
		// 自动权限：执行完成后才发真实终态，等待阶段不误报成功。
		autoResult, early, earlyResp, earlyLabel, earlyErr := s.finalizeAutoCanvasTool(ctx, fence, callID, name, *staged)
		if early {
			if earlyLabel != "" {
				resultLabel = earlyLabel
			}
			return earlyResp, earlyErr
		}
		result = autoResult
	}
	if execErr != nil {
		class := agentdto.ErrorClassUpstreamFailure
		if errors.Is(execErr, context.Canceled) || errors.Is(execErr, context.DeadlineExceeded) {
			class = agentdto.ErrorClassTimeout
		}
		result = agentservice.ToolErrorResult("tool_error", sanitizeAgentError(execErr.Error()), class, agentdto.RequiredActionReportToUser)
	}
	if timeoutResult := timeoutOrCancelResult(toolCtx, name, result); timeoutResult != nil {
		result = timeoutResult
	}
	if result == nil {
		result = agentservice.ToolErrorResult("tool_result_missing", "工具没有返回明确结果", agentdto.ErrorClassInternal, agentdto.RequiredActionReportToUser)
	}
	class := agentservice.ClassifyToolResult(result)
	if class.Status == agentdto.ToolStatusPending {
		agentservice.ApplyToolErrorContract(result)
		if err := s.updateToolPendingReview(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, callID, "", name, result, time.Now().UTC()); errors.Is(err, ErrStaleLease) {
			return agentdto.BridgeToolResponse{}, err
		}
		resultLabel = "pending"
		s.recordToolCallMetric(agentdto.ToolStatusPending, name)
		return toolResponseFromResult(result, terminate), nil
	}
	hideReadTools := updateReadCacheAfterTool(readCache, name, cacheable, cachedRead, cacheArgs, result, class.Status)
	if class.Status == agentdto.ToolStatusFailed {
		if code := stringValue(result["code"]); strings.Contains(code, "budget_exceeded") && s.metrics != nil && s.metrics.AgentBudgetRejections != nil {
			s.metrics.AgentBudgetRejections.WithLabelValues(code).Inc()
		}
	}
	if clearErr := clearTrackedTasks(); errors.Is(clearErr, ErrStaleLease) {
		return agentdto.BridgeToolResponse{}, ErrStaleLease
	}
	extra := map[string]any{}
	if agentStateChanged || hideReadTools || len(stagedImages) > 0 {
		// 仅向事务内最新 runState 增量合并本次工具实际改动的字段，严禁整包覆盖并发写入的状态字段。
		extra["__mutate_state"] = func(st *runState) {
			if agentStateChanged {
				st.AgentState = updatedAgentState
			}
			if hideReadTools {
				st.HideReadToolsForNextStep = true
			}
			if len(stagedImages) > 0 {
				st.PendingImageInspections = append(st.PendingImageInspections, stagedImages...)
				st.ImageInspectCalls += len(stagedImages)
				if st.ImageInspectCounts == nil {
					st.ImageInspectCounts = map[string]int{}
				}
				for _, item := range stagedImages {
					if item.NodeID != "" {
						st.ImageInspectCounts[item.NodeID]++
					}
				}
			}
		}
	}
	if canvasChanged != nil {
		extra["__canvas_changed"] = canvasChanged
	}
	actual, _, writeErr := s.writeToolTerminal(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, callID, name, result, extra)
	if writeErr != nil {
		return agentdto.BridgeToolResponse{}, writeErr
	}
	finalClass := agentservice.ClassifyToolResult(actual)
	resultLabel = finalClass.Status
	s.recordToolCallMetric(finalClass.Status, name)
	if canvasChanged != nil {
		if err := s.emitCanvasChangedEvent(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, *canvasChanged); errors.Is(err, ErrStaleLease) {
			return agentdto.BridgeToolResponse{}, err
		}
	}
	if finalClass.Status == agentdto.ToolStatusDeferred {
		terminate = false
	}
	return toolResponseFromResult(actual, terminate), nil
}

// HandleToolValidation 接收 Pi 在 /tool 前本地 Schema 校验失败的回报，严格绑定不可变 RunLeaseFence，按 run+callId 去重并进入统一纠正/终态。
func (s *Service) HandleToolValidation(ctx context.Context, fence agentdto.RunLeaseFence, req agentdto.BridgeToolValidationRequest) (agentdto.BridgeToolResponse, error) {
	if !fence.Valid() {
		return agentdto.BridgeToolResponse{}, ErrStaleLease
	}
	if req.RunID != "" && req.RunID != fence.RunID {
		return agentdto.BridgeToolResponse{}, ErrStaleLease
	}
	if req.ProtocolVersion != agentdto.BridgeProtocolVersion {
		return toolResponseFromResult(agentservice.ToolErrorResult("protocol_version_mismatch", "Bridge 协议版本不一致", agentdto.ErrorClassInvalidArguments, agentdto.RequiredActionReportToUser), false), nil
	}
	runID := fence.RunID
	name := strings.TrimSpace(req.Name)
	callID := strings.TrimSpace(req.CallID)
	if callID == "" {
		return toolResponseFromResult(toolgate.ArgsParseErrorResult(name, "缺少 callId"), false), nil
	}
	if !agentservice.IsAllowedTool(name) {
		result := agentservice.ToolErrorResult("unsupported_tool", "模型返回了不允许的工具 "+name, agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		return toolResponseFromResult(result, false), nil
	}
	run, state, err := s.loadActiveRunFenced(ctx, fence)
	if err != nil {
		if errors.Is(err, ErrRunClosed) {
			return toolResponseFromResult(runClosedResult(), false), nil
		}
		return agentdto.BridgeToolResponse{}, err
	}
	active, guardErr := s.accountActive(ctx, run.UserID)
	if guardErr != nil {
		return agentdto.BridgeToolResponse{}, guardErr
	}
	if !active {
		_ = s.cancelRunForDisabledAccount(ctx, run.ID)
		return accountDisabledToolResponse(), nil
	}
	if s.ports.Workspace.Canvas == nil {
		return agentdto.BridgeToolResponse{}, errors.New("画布能力未配置")
	}
	accessSnapshot, accessErr := s.ports.Workspace.Canvas.GetProject(ctx, run.UserID, run.ProjectID)
	if accessErr != nil {
		return toolResponseFromResult(classifyCanvasAccessError(ctx, accessErr), false), nil
	}
	if accessSnapshot.ID != run.ProjectID || run.UserID == "" || run.ProjectID == "" {
		result := agentservice.ToolErrorResult("canvas_not_found", "画布不存在或无权访问", agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		return toolResponseFromResult(result, false), nil
	}
	canonical, supplied, malformed, malformedKind := toolgate.BridgeRequestCanonical(req.Arguments, req.ArgumentsError, req.ArgumentsDigest)
	existing, found, lookupErr := s.store.GetToolCall(ctx, runID, callID)
	if lookupErr != nil {
		return agentdto.BridgeToolResponse{}, lookupErr
	}
	if found && existing != nil {
		// 预写的参数错误回执在此原样回放；同调用同身份不重复计数，异参由 existingToolCallResponse 拒绝。
		resp, handled, handleErr := s.existingToolCallResponse(ctx, existing, name, canonical, fence)
		if handled || handleErr != nil {
			return resp, handleErr
		}
	}
	record, created, startErr := s.startToolCallTx(ctx, fence, callID, name, canonical)
	if startErr != nil {
		if errors.Is(startErr, ErrStaleLease) {
			return agentdto.BridgeToolResponse{}, startErr
		}
		if errors.Is(startErr, ErrRunClosed) {
			return toolResponseFromResult(runClosedResult(), false), nil
		}
		return agentdto.BridgeToolResponse{}, startErr
	}
	if !created {
		resp, handled, handleErr := s.existingToolCallResponse(ctx, record, name, canonical, fence)
		if handled || handleErr != nil {
			return resp, handleErr
		}
	}
	policy, policyErr := s.loadToolPolicy(ctx, runID, run.UserID, "tool")
	if policyErr != nil {
		s.metricsIncAgentTool("rejected", name)
		s.metricsIncToolPolicyRejection(name, toolRejectReasonPolicyUnavailable)
		result := agentservice.ToolErrorResult("tool_policy_unavailable", "工具配置暂不可用，请稍后重试", agentdto.ErrorClassStateConflict, agentdto.RequiredActionRetry)
		result["retryable"] = true
		return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
	}
	allowedDefinitions, decisions := evaluateTools(toolRuntimeContext(state), policy)
	decision, knownTool := decisions[name]
	if !knownTool || !decision.Allowed {
		s.metricsIncAgentTool("rejected", name)
		if knownTool {
			s.metricsIncToolPolicyRejection(name, decision.Reason)
		}
		code, message := "tool_unavailable", "该工具当前运行条件未满足"
		if decision.Reason == toolRejectReasonDisabled {
			code, message = "tool_disabled", "该工具已被管理员禁用"
		} else if labels := toolConditionLabelText(decision.Conditions); labels != "" {
			message += "：" + labels
		}
		result := agentservice.ToolErrorResult(code, message, agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		result["taskSubmitted"] = false
		return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
	}
	permission, permissionErr := s.store.Permission(ctx, run.UserID, run.ProjectID, run.ConversationID)
	if permissionErr != nil {
		return agentdto.BridgeToolResponse{}, permissionErr
	}
	if agentservice.IsWriteTool(name) || name == "memory_update" {
		if permission.Mode == "read_only" {
			result := agentservice.ToolErrorResult("read_only", "当前会话只读", agentdto.ErrorClassPermissionViolation, agentdto.RequiredActionAskUser)
			return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
		}
		pending, e := s.store.HasPending(ctx, run.UserID, runID)
		if e != nil {
			return agentdto.BridgeToolResponse{}, e
		}
		if pending {
			result := map[string]any{
				"ok": false, "code": agentdto.ToolDeferredApprovalDeferred, "deferred": true,
				"deferredCode": agentdto.ToolDeferredApprovalDeferred,
				"message":      "请先处理待审批操作", "requiredAction": agentdto.RequiredActionResend,
				"taskSubmitted": false,
			}
			actual, _, writeErr := s.writeToolTerminal(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, callID, name, result, nil)
			if writeErr != nil {
				return agentdto.BridgeToolResponse{}, writeErr
			}
			return toolResponseFromResult(actual, false), nil
		}
	}
	exposed := toolgate.ExposedSchemasForRun(state.ExposedToolNames, allowedDefinitions)
	var result map[string]any
	switch {
	case malformed:
		result = toolgate.ParameterReceipt(name, callID, toolgate.MalformedArgumentsIssue(malformedKind), exposed)
	case len(req.Arguments) > agentservice.MaxToolArgumentBytes:
		result = toolgate.ParameterReceipt(name, callID, toolgate.MalformedArgumentsIssue("too_long"), exposed)
	default:
		if validationErr := tools.ValidateArgumentsAt(name, supplied, ""); validationErr != nil {
			result = toolgate.ValidateToolResultReceipt(name, callID, validationErr.Result("invalid_arguments"), exposed)
		} else {
			code := strings.TrimSpace(req.Code)
			if code == "" {
				code = "tool_validation_failed"
			}
			message := strings.TrimSpace(req.Message)
			field, issue, expected, guidance := "", "invalid_arguments", "", ""
			if len(req.Issues) > 0 {
				first := req.Issues[0]
				field, issue, expected, guidance = first.Field, first.Issue, first.Expected, first.Guidance
			}
			if message == "" {
				message = "工具参数校验失败"
			}
			result = agentservice.ToolValidationFailureResult(name, code, message, field, issue, expected, guidance, nil)
			result["reason"] = agentdto.InvalidArgumentsReason
			result["taskSubmitted"] = false
			result["callId"] = callID
			if len(req.Issues) > 0 {
				issues := make([]map[string]any, 0, len(req.Issues))
				for _, item := range req.Issues {
					issues = append(issues, map[string]any{
						"field": item.Field, "issue": item.Issue, "expected": item.Expected, "guidance": item.Guidance,
					})
				}
				result["issues"] = issues
			}
			toolgate.AttachExposedToolContract(result, name, exposed)
		}
	}
	agentservice.ApplyToolErrorContract(result)
	if reqCode := strings.TrimSpace(req.Code); reqCode != "" {
		// Pi 校验回调保留原始校验 code（tool_validation_failed），reason/字段仍由服务端统一生成。
		result["code"] = reqCode
	}
	actual, _, writeErr := s.writeToolTerminal(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, callID, name, result, nil)
	if writeErr != nil {
		return agentdto.BridgeToolResponse{}, writeErr
	}
	// Pi 在 /tool 前拒绝的调用按已声明身份和租约去重：重复回报同 callId 只读已有结果（含服务端预写回执）。
	return toolResponseFromResult(actual, false), nil
}
