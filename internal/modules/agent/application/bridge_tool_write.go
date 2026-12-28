package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// 使用别名避免与 dto 包名冲突的局部写法。
type dtoActionCardAlias = agentdto.ActionCard

func waitingIDOf(waiting *agentmodel.WaitingCall) string {
	if waiting == nil {
		return ""
	}
	return waiting.ID
}

// executePresentChoicesTool 登记结构化表单等待调用，使当前回合停驻等待用户输入；
// 严格透传不可变 RunLeaseFence 至等待挂接事务，杜绝失租旧实例越权写入。
func (s *Service) executePresentChoicesTool(
	ctx context.Context,
	fence agentdto.RunLeaseFence,
	run *agentdto.AgentRun,
	callID string,
	args map[string]any,
) (result map[string]any, terminate bool, pendingHandled bool, execErr error) {
	if !fence.Valid() || run == nil || fence.RunID != run.ID {
		return nil, false, false, ErrStaleLease
	}
	raw, _ := json.Marshal(args)
	var input struct {
		Fields  []agentdto.WorkField `json:"fields"`
		Version int64                `json:"workVersion"`
	}
	if e := json.Unmarshal(raw, &input); e != nil {
		return nil, false, false, e
	}
	if len(input.Fields) == 0 {
		return nil, false, false, kernel.BadRequest("present_choices 需要至少一个结构化字段")
	}
	meta := &workMeta{runtime: "api", runID: fence.RunID, callID: callID, fence: fence}
	snapshot, e := s.conversationWork(ctx, run.UserID, agentdto.WorkRequest{
		Project: run.ProjectID, Conversation: run.ConversationID, Fields: input.Fields, Version: input.Version,
	}, "propose", meta)
	if e != nil {
		return nil, false, false, e
	}
	if snapshot.Waiting == nil || snapshot.Form == nil {
		return nil, false, false, kernel.NewBusinessError("idempotency_key_conflict", "等待表单状态异常，请刷新")
	}
	return pendingToolResult(agentdto.ToolPendingWaitingInput, "等待用户输入", map[string]any{
		"workVersion": snapshot.Version, "waitingInput": true,
		"waitingCallId": snapshot.Waiting.ID, "formId": snapshot.Form.ID, "formVersion": snapshot.Form.Version, "kind": "form",
	}), true, true, nil
}

type mediaProposalExecOutcome struct {
	result         map[string]any
	terminate      bool
	pendingHandled bool
	early          bool
	earlyResp      agentdto.BridgeToolResponse
	earlyLabel     string
	earlyErr       error
	execErr        error
}

// executeMediaProposalTool 执行媒体支付预检、审批卡片暂存（或自动权限直达提交）并处理预算与待核对状态。
func (s *Service) executeMediaProposalTool(
	ctx context.Context,
	fence agentdto.RunLeaseFence,
	run *agentdto.AgentRun,
	state *runState,
	callID, name string,
	policyRevision, accessRevision, permissionVersion int64,
	proposal mediaProposal,
) mediaProposalExecOutcome {
	runID := fence.RunID
	fenceCopy := fence
	card, decision, prepErr := s.preparePayment(ctx, agentdto.ActionIntent{
		RunID: runID, CallID: callID, Runtime: "api", PermissionVersion: permissionVersion,
		ProjectID: run.ProjectID, ConversationID: run.ConversationID, UserID: run.UserID,
		Tool: name, PolicyRevision: policyRevision, Revision: accessRevision,
	}, proposal, &fenceCopy)
	var budgetErr *mediaBudgetError
	switch {
	case errors.Is(prepErr, ErrStaleLease):
		return mediaProposalExecOutcome{early: true, earlyErr: prepErr}
	case errors.As(prepErr, &budgetErr):
		return mediaProposalExecOutcome{
			result: agentservice.ToolErrorResult(budgetErr.Code, budgetErr.Message, agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser),
		}
	case prepErr != nil:
		return mediaProposalExecOutcome{execErr: prepErr}
	}
	granted := decision.AutoExecute
	var waiting *agentmodel.WaitingCall
	now := time.Now().UTC()
	_, stageErr := s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, dbRun *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		if stageTxErr := tx.StageAction(ctx, &card); stageTxErr != nil {
			return nil, stageTxErr
		}
		if granted {
			return nil, nil
		}
		freshState, parseErr := parseRunState(dbRun.StateJSON)
		if parseErr != nil {
			return nil, parseErr
		}
		updates, registered, waitErr := s.stageApprovalWaiting(ctx, tx, dbRun, freshState, emit, &card, now)
		if waitErr != nil {
			return nil, waitErr
		}
		waiting = registered
		if updates == nil {
			updates = map[string]any{}
		}
		return updates, nil
	})
	if stageErr != nil {
		if errors.Is(stageErr, ErrStaleLease) {
			return mediaProposalExecOutcome{early: true, earlyErr: stageErr}
		}
		return mediaProposalExecOutcome{execErr: stageErr}
	}
	if !granted {
		return mediaProposalExecOutcome{
			pendingHandled: true,
			terminate:      true,
			result: pendingToolResult(agentdto.ToolPendingWaitingApproval, "待用户确认，尚未执行", map[string]any{
				"waitingCallId": waitingIDOf(waiting), "approvalId": card.Approval.ID, "intentId": card.Intent.ID,
				"formId": card.Approval.ID, "formVersion": card.Intent.Version, "version": card.Intent.Version, "kind": "approval",
			}),
		}
	}
	done, autoErr := s.autoMedia(ctx, card)
	if freshRun, found, loadErr := s.store.GetRun(ctx, runID); loadErr == nil && found && freshRun != nil {
		if freshState, parseErr := parseRunState(freshRun.StateJSON); parseErr == nil {
			state.GeneratedMediaTasks = freshState.GeneratedMediaTasks
			state.GeneratedVideoSecs = freshState.GeneratedVideoSecs
		}
	}
	if autoErr != nil {
		code := "media_generation_failed"
		message := autoErr.Error()
		class := agentdto.ErrorClassUpstreamFailure
		var appErr *kernel.AppError
		if errors.As(autoErr, &appErr) && appErr != nil {
			if appErr.Reason != "" {
				code = string(appErr.Reason)
			}
			if appErr.Message != "" {
				message = appErr.Message
			}
			if appErr.Reason == kernel.ReasonAgentBudgetExceeded {
				class = agentdto.ErrorClassAdmissionFailure
			}
		}
		return mediaProposalExecOutcome{
			result: agentservice.ToolErrorResult(code, message, class, agentdto.RequiredActionReportToUser),
		}
	}
	if done.Attempt.State == "completed" {
		var receipt map[string]any
		if json.Unmarshal([]byte(done.Attempt.Receipt), &receipt) == nil && receipt != nil {
			return mediaProposalExecOutcome{result: receipt}
		}
		return mediaProposalExecOutcome{result: map[string]any{"ok": true, "submitted": true}}
	}
	pending := pendingToolResult(agentdto.ToolPendingNeedsReview, "媒体提交结果待核对", map[string]any{"approvalId": done.Approval.ID, "requiredAction": agentdto.RequiredActionReview})
	if err := s.updateToolPendingReview(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, callID, done.Approval.ID, name, pending, time.Now().UTC()); errors.Is(err, ErrStaleLease) {
		return mediaProposalExecOutcome{early: true, earlyErr: err}
	}
	s.recordToolCallMetric(agentdto.ToolStatusPending, name)
	return mediaProposalExecOutcome{
		early:      true,
		earlyLabel: "pending",
		earlyResp:  toolResponseFromResult(pending, false),
	}
}

// finalizeAutoCanvasTool 在自动权限下提交已暂存的画布写入并投影结果或转入待核对状态。
func (s *Service) finalizeAutoCanvasTool(
	ctx context.Context,
	fence agentdto.RunLeaseFence,
	callID, name string,
	staged dtoActionCardAlias,
) (result map[string]any, early bool, earlyResp agentdto.BridgeToolResponse, earlyLabel string, earlyErr error) {
	done, autoErr := s.autoCanvas(ctx, staged)
	if autoErr != nil {
		return agentservice.ToolErrorResult("canvas_write_failed", autoErr.Error(), agentdto.ErrorClassUpstreamFailure, agentdto.RequiredActionReportToUser), false, agentdto.BridgeToolResponse{}, "", nil
	}
	if done.Attempt.State == "completed" {
		var cmd frozenCanvas
		_ = json.Unmarshal([]byte(done.Intent.Command), &cmd)
		result = cloneObjectMap(cmd.Result)
		result["ok"] = true
		if done.Approval.ID != "" {
			result["approvalId"] = done.Approval.ID
		}
		var receipt canvasAttemptReceipt
		if json.Unmarshal([]byte(done.Attempt.Receipt), &receipt) == nil {
			result["revision"] = receipt.Revision
			result["mutationId"] = receipt.MutationID
			if receipt.ProjectTitle != "" {
				result["projectTitle"] = receipt.ProjectTitle
			}
			if receipt.Undo != nil {
				result["undo"] = receipt.Undo
				if receipt.UndoStatus != "" {
					result["undoStatus"] = receipt.UndoStatus
				} else {
					result["undoStatus"] = agentmodel.CanvasMutationStatusApplied
				}
			}
		}
		return result, false, agentdto.BridgeToolResponse{}, "", nil
	}
	// 结果未知：保留调用 pending 待核对。
	pending := pendingToolResult(agentdto.ToolPendingNeedsReview, "画布提交结果待核对", map[string]any{"approvalId": done.Approval.ID, "requiredAction": agentdto.RequiredActionReview})
	if err := s.updateToolPendingReview(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, callID, done.Approval.ID, name, pending, time.Now().UTC()); errors.Is(err, ErrStaleLease) {
		return nil, true, agentdto.BridgeToolResponse{}, "", err
	}
	s.recordToolCallMetric(agentdto.ToolStatusPending, name)
	return nil, true, toolResponseFromResult(pending, false), "pending", nil
}

// handleMemoryUpdateTool 在同一 fenced 事务内完成记忆写入、调用终态与事件，保持原子性且走统一终态语义。
func (s *Service) handleMemoryUpdateTool(
	ctx context.Context,
	fence agentdto.RunLeaseFence,
	run *agentdto.AgentRun,
	callID string,
	args map[string]any,
	memoryMode, profileJSON string,
	state *runState,
	readCache *agentservice.ReadCache,
) (agentdto.BridgeToolResponse, error) {
	runID := fence.RunID
	raw, err := json.Marshal(args)
	if err != nil {
		result := agentservice.ToolErrorResult("invalid_arguments", "memory_update 参数无效", agentdto.ErrorClassInvalidArguments, agentdto.RequiredActionFixArguments)
		return s.finishToolFailureResult(ctx, fence, callID, "memory_update", result, nil)
	}
	var input agentdto.MemoryUpdateInput
	if err := json.Unmarshal(raw, &input); err != nil {
		result := agentservice.ToolErrorResult("invalid_arguments", "memory_update 参数无效", agentdto.ErrorClassInvalidArguments, agentdto.RequiredActionFixArguments)
		return s.finishToolFailureResult(ctx, fence, callID, "memory_update", result, nil)
	}
	if s.memory == nil {
		result := agentservice.ToolErrorResult("memory_unavailable", "长期记忆能力未配置", agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		return s.finishToolFailureResult(ctx, fence, callID, "memory_update", result, nil)
	}
	toolCtx := agentdto.MemoryToolContext{
		UserID: run.UserID, RunID: runID, CallID: callID,
		MemoryMode: memoryMode, ProfileJSON: profileJSON,
	}
	var result map[string]any
	var memoryUpdated *agentdto.MemoryUpdatedPayload
	updates := map[string]any{
		"active_task_id": "",
	}
	_, txErr := s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, _ *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		updateResult, event, updateErr := s.memory.UpdateMemoryInStore(ctx, tx, toolCtx, input)
		if updateErr != nil {
			return nil, updateErr
		}
		if updateResult == nil {
			updateResult = map[string]any{"ok": true}
		}
		result = updateResult
		memoryUpdated = event
		agentservice.ApplyToolErrorContract(result)
		finalClass := agentservice.ClassifyToolResult(result)
		if finalClass.Status == agentdto.ToolStatusPending {
			return nil, errNoop
		}
		encoded := agentservice.EncodeToolResult(result)
		updated, err := tx.UpdateToolCallTerminal(ctx, runID, callID, finalClass.Status, finalClass.Outcome, finalClass.ErrorClass, encoded, fence.LeaseEpoch)
		if err != nil {
			return nil, err
		}
		if !updated {
			return nil, errToolAlreadyTerminal
		}
		switch finalClass.Status {
		case agentdto.ToolStatusCompleted:
			if err := emit(agentdto.EventToolCompleted, buildToolCompletedPayload(callID, "memory_update", finalClass, result, nil)); err != nil {
				return nil, err
			}
		case agentdto.ToolStatusDeferred:
			if err := emit(agentdto.EventToolDeferred, buildToolDeferredPayload(callID, "memory_update", finalClass, result)); err != nil {
				return nil, err
			}
		default:
			if err := emit(agentdto.EventToolFailed, buildToolFailedPayload(callID, "memory_update", finalClass, result, nil)); err != nil {
				return nil, err
			}
		}
		if memoryUpdated != nil {
			if err := emit(agentdto.EventMemoryUpdated, *memoryUpdated); err != nil {
				return nil, err
			}
		}
		return updates, nil
	})
	if txErr != nil {
		if errors.Is(txErr, errNoop) || errors.Is(txErr, errToolAlreadyTerminal) {
			actual, _, writeErr := s.writeToolTerminal(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, callID, "memory_update", result, nil)
			if writeErr != nil {
				return agentdto.BridgeToolResponse{}, writeErr
			}
			return toolResponseFromResult(actual, false), nil
		}
		if errors.Is(txErr, ErrStaleLease) {
			s.metricsIncAgentTool("rejected", "memory_update")
			return agentdto.BridgeToolResponse{}, txErr
		}
		if errors.Is(txErr, ErrRunClosed) {
			s.metricsIncAgentTool("rejected", "memory_update")
			return toolResponseFromResult(runClosedResult(), false), nil
		}
		if s.memory != nil {
			s.memory.RecordMemoryUpdateError()
		}
		// 记忆写入事务已回滚，单独写失败终态。
		failure := agentservice.ToolErrorResult("tool_error", txErr.Error(), agentdto.ErrorClassInternal, agentdto.RequiredActionReportToUser)
		return s.finishToolFailureResult(ctx, fence, callID, "memory_update", failure, nil)
	}
	if readCache != nil {
		readCache.Invalidate()
	}
	s.memory.RecordMemoryUpdate(toolCtx, memoryUpdated)
	s.recordToolCallMetric(agentdto.ToolStatusCompleted, "memory_update")
	return toolResponseFromResult(result, false), nil
}
