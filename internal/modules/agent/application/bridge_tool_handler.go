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
	defer func() { recordBridgeDuration(s.metrics, "tool", resultLabel, started) }()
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
	allowedDefinitions, decisions := toolgate.Evaluate(toolRuntimeContext(state), policy)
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
		if labels := toolgate.ConditionLabelText(decision.Conditions); labels != "" {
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
		CallID: callID, PermissionMode: permission.Mode, Selection: decodeModelSelection(run.ModelSelectionJSON),
		AgentState: state.AgentState, SkillPool: state.SkillPool,
		KnowledgeAutoSystem:   state.Knowledge.AutoSystem,
		KnowledgePresets:      append([]string(nil), state.Knowledge.Presets...),
		KnowledgePinnedIDs:    state.Knowledge.PinnedSourceIDs,
		KnowledgeMentionedIDs: state.Knowledge.MentionedSourceIDs,
		AgentTurnID:           run.AgentTurnID, MaxCredits: run.MaxCredits, MaxSteps: run.MaxSteps,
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
	if runCtx, runCtxErr := getRunContext(ctx, s.store, runID); runCtxErr == nil && runCtx != nil {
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
	if tools.IsBridgeWriteTool(name) {
		// 本地设备写操作（bridge_submit_job / bridge_cancel_job）：
		// auto 模式下受控本地创作命令（bridge_submit_job）直接放行派发（本机端仍有安全门保护）；
		// request_approval 模式以及 bridge_cancel_job 一律冻结 Stage="bridge" 审批卡等待人工确认。
		execCtx.PreviewBridge = func(frozen tools.BridgeFrozenCommand) error {
			frozen.LeaseOwner = fence.LeaseOwner
			frozen.LeaseEpoch = fence.LeaseEpoch
			raw, marshalErr := json.Marshal(frozen)
			if marshalErr != nil {
				return marshalErr
			}
			now := time.Now().UTC()
			card, freezeErr := s.freezeStep(ctx, agentdto.ActionIntent{
				UserID: run.UserID, ProjectID: run.ProjectID, ConversationID: run.ConversationID,
				Runtime: "api", PermissionVersion: permission.Version, RunID: run.ID, CallID: callID,
				Tool: name, Stage: "bridge", Version: 1, Revision: accessSnapshot.Revision,
				PolicyRevision: policy.Revision, Command: string(raw),
			}, now)
			if freezeErr != nil {
				return freezeErr
			}
			var registered *agentmodel.WaitingCall
			_, txErr := s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, dbRun *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
				freshState, parseErr := parseRunState(dbRun.StateJSON)
				if parseErr != nil {
					return nil, parseErr
				}
				if stageErr := tx.StageAction(ctx, &card); stageErr != nil {
					return nil, stageErr
				}
				updates, w, waitErr := s.stageApprovalWaiting(ctx, tx, dbRun, freshState, emit, &card, now)
				if waitErr != nil {
					return nil, waitErr
				}
				registered = w
				if updates == nil {
					updates = map[string]any{}
				}
				return updates, nil
			})
			if txErr != nil {
				return txErr
			}
			staged = &card
			waitApproval = true
			stagedWaiting = registered
			return nil
		}
	} else if agentservice.IsWriteTool(name) && !agentservice.IsMediaTool(name) {
		// 严禁为媒体工具绑定 stageCanvas，防止 alreadyBound 竞态穿透普通审批写入永久 loading 僵尸节点（P1-4）。
		var batchTools []string
		if name == "apply_canvas_batch" {
			batchTools = toolgate.ExtractBatchChildTools(args)
		}
		execCtx.Preview = func(revision int64, ops []map[string]any, details map[string]any, effects tools.ToolSideEffects) error {
			card, waiting, needApproval, e := s.stageCanvas(ctx, fence, run, callID, name, policy.Revision, revision, ops, details, effects, permission.Version, batchTools)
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
			meta := &workMeta{runtime: "api", runID: fence.RunID, callID: callID, fence: fence}
			snapshot, e := s.conversationWork(ctx, run.UserID, agentdto.WorkRequest{
				Project: run.ProjectID, Conversation: run.ConversationID, Steps: input.Steps, Version: input.Version,
			}, "propose", meta)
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
			if execErr == nil && (name == "get_canvas_summary" || name == "set_agent_state") {
				attachCurrentWorkVersion(ctx, s.store, run.UserID, run.ProjectID, run.ConversationID, result)
			}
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
		// 统一复用 toolgate.ClassifyAppError，按 400/403/404/409/超时等语义精确归类，
		// 避免将工具参数/状态冲突（如 set_agent_state 不可修改已有步骤条件）误标为 upstream_failure。
		result = toolgate.ClassifyAppError("tool_error", execErr)
		if msg, ok := result["message"].(string); ok {
			result["message"] = sanitizeAgentError(msg)
		}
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
	var sideEffects *toolTerminalSideEffects
	if agentStateChanged || hideReadTools || len(stagedImages) > 0 || canvasChanged != nil {
		sideEffects = &toolTerminalSideEffects{
			CanvasChanged: canvasChanged,
		}
		if agentStateChanged || hideReadTools || len(stagedImages) > 0 {
			// 仅向事务内最新 runState 增量合并本次工具实际改动的字段，严禁整包覆盖并发写入的状态字段。
			sideEffects.MutateRunState = func(st *runState) {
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
	}
	actual, _, writeErr := s.writeToolTerminal(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, callID, name, result, sideEffects)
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
