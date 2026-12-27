package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// settlePreviousResumeTx 在同一事务内确认上一恢复等待已消费并收尾，再登记新的等待 B。
func (s *Service) settlePreviousResumeTx(ctx context.Context, tx *repository.Store, run *agentdto.AgentRun, state *runState, emit func(string, any) error, now time.Time) (map[string]any, error) {
	updates := map[string]any{}
	if run == nil || strings.TrimSpace(run.ResumeWaitingCallID) == "" {
		return updates, nil
	}
	waiting, found, err := tx.GetWaitingCallByID(ctx, run.ResumeWaitingCallID)
	if err != nil {
		return nil, err
	}
	if !found || waiting == nil {
		updates["resume_waiting_call_id"] = ""
		updates["resume_epoch"] = int64(0)
		if state != nil {
			state.PendingConsumeWaitingCallID = ""
		}
		return updates, nil
	}
	if waiting.Status == agentdto.WaitingCallStatusResuming && waiting.ConsumedAt != nil {
		ok, completeErr := tx.CompleteWaitingCallResume(ctx, waiting.ID, waiting.FormID, waiting.FormVersion, waiting.ResumeEpoch, now)
		if completeErr != nil {
			return nil, completeErr
		}
		if ok {
			if _, finalizeErr := s.finalizeWaitingToolCallTx(ctx, tx, run.ID, waiting, waiting.ResumeJSON, run.LeaseEpoch, emit, now); finalizeErr != nil {
				return nil, finalizeErr
			}
		}
		updates["resume_waiting_call_id"] = ""
		updates["resume_epoch"] = int64(0)
		if state != nil {
			state.PendingConsumeWaitingCallID = ""
		}
		return updates, nil
	}
	if waiting.Status == agentdto.WaitingCallStatusResumed || waiting.Status == agentdto.WaitingCallStatusCancelled || waiting.Status == agentdto.WaitingCallStatusExpired {
		updates["resume_waiting_call_id"] = ""
		updates["resume_epoch"] = int64(0)
		if state != nil {
			state.PendingConsumeWaitingCallID = ""
		}
	}
	return updates, nil
}

// closeRunWaitsAndToolsTx 在 Run 终态事务内检查全部关联等待与调用，一次写入确定终态或关闭原因。
func closeRunWaitsAndToolsTx(ctx context.Context, tx *repository.Store, runID, reason string, now time.Time, emit func(string, any) error) error {
	waitings, err := tx.ListWaitingCallsForRun(ctx, runID)
	if err != nil {
		return err
	}
	for i := range waitings {
		w := &waitings[i]
		if w.Status != agentdto.WaitingCallStatusWaiting && w.Status != agentdto.WaitingCallStatusReady && w.Status != agentdto.WaitingCallStatusResuming {
			continue
		}
		changed, err := tx.CancelWaitingCall(ctx, w.ID, agentdto.WaitingCallStatusCancelled, reason, now)
		if err != nil {
			return err
		}
		if changed && emit != nil {
			w.Status = agentdto.WaitingCallStatusCancelled
			w.CloseReason = reason
			if err := emit(agentdto.EventWaitingCall, waitingCallEventPayload(w)); err != nil {
				return err
			}
		}
	}
	calls, err := tx.ListToolCallsByRun(ctx, runID)
	if err != nil {
		return err
	}
	for i := range calls {
		call := &calls[i]
		if call.Status != agentdto.ToolStatusRunning && call.Status != agentdto.ToolStatusPending && call.Status != agentdto.ToolStatusInterrupted {
			continue
		}
		class := agentservice.ToolClassification{
			Status: agentdto.ToolStatusDeferred, Outcome: "deferred",
			Code: agentdto.ToolDeferredCancelled, DeferredCode: agentdto.ToolDeferredCancelled,
			Message: reason, RequiredAction: agentdto.RequiredActionReportToUser,
		}
		if strings.Contains(reason, "run_terminal") {
			class.Message = "Run 已结束，未执行调用已关闭"
		}
		result := map[string]any{
			"ok": false, "code": class.Code, "deferred": true, "deferredCode": class.Code,
			"message": class.Message, "reason": reason, "requiredAction": class.RequiredAction,
		}
		updated, err := tx.UpdateToolCallTerminal(ctx, runID, call.CallID, agentdto.ToolStatusDeferred, "deferred", "", agentservice.EncodeToolResult(result), call.LeaseEpoch)
		if err != nil {
			return err
		}
		if updated && emit != nil {
			if err := emit(agentdto.EventToolDeferred, buildToolDeferredPayload(call.CallID, call.ToolName, class, result)); err != nil {
				return err
			}
		}
	}
	return nil
}

// projectWaitingDeferredTx 把等待/未执行调用投影为非错误 deferred 终态（过期、让位、取消等）。
func (s *Service) projectWaitingDeferredTx(ctx context.Context, tx *repository.Store, runID string, w *agentmodel.WaitingCall, code, reason, userTaskID string, emit func(string, any) error, now time.Time) (bool, error) {
	if w == nil || strings.TrimSpace(w.CallID) == "" {
		return false, nil
	}
	call, found, err := tx.GetToolCall(ctx, runID, w.CallID)
	if err != nil || !found || call == nil {
		return false, err
	}
	if call.Status != agentdto.ToolStatusPending && call.Status != agentdto.ToolStatusRunning && call.Status != agentdto.ToolStatusInterrupted {
		return false, nil
	}
	required := agentdto.RequiredActionReview
	if code == agentdto.ToolDeferredSupersededByNode || code == agentdto.ToolDeferredApprovalDeferred {
		required = agentdto.RequiredActionResend
	}
	if code == agentdto.ToolDeferredCancelled {
		required = agentdto.RequiredActionReportToUser
	}
	result := map[string]any{
		"ok": false, "code": code, "deferred": true, "deferredCode": code,
		"message": reason, "reason": reason, "requiredAction": required,
		"waitingCallId": w.ID, "approvalId": w.FormID, "executed": false,
	}
	if userTaskID != "" {
		result["userTaskId"] = userTaskID
	}
	class := agentservice.ToolClassification{
		Status: agentdto.ToolStatusDeferred, Outcome: "deferred", Code: code, DeferredCode: code,
		Message: reason, RequiredAction: required,
	}
	updated, err := tx.UpdateToolCallTerminal(ctx, runID, w.CallID, agentdto.ToolStatusDeferred, "deferred", "", agentservice.EncodeToolResult(result), call.LeaseEpoch)
	if err != nil || !updated {
		return false, err
	}
	if emit != nil {
		if err := emit(agentdto.EventToolDeferred, buildToolDeferredPayload(w.CallID, kernel.FirstNonEmpty(w.ToolName, call.ToolName), class, result)); err != nil {
			return false, err
		}
	}
	return true, nil
}

// consumeResumeWaitingIfNeeded 在后续模型步持久记录中确认恢复载荷已消费：
// 先要求请求历史包含稳定阶段标识；若快照尚未到达则记录待确认，快照到达后补消费；
// 已注入则由 CAS 标记 consumed 并投影等待调用终态，所有写入严格绑定不可变 RunLeaseFence。
func (s *Service) consumeResumeWaitingIfNeeded(ctx context.Context, fence agentdto.RunLeaseFence, run *agentdto.AgentRun, state *runState, rawMessages []json.RawMessage) error {
	if !fence.Valid() {
		return ErrStaleLease
	}
	if run == nil || strings.TrimSpace(run.ResumeWaitingCallID) == "" {
		return nil
	}
	waiting, found, err := s.store.GetWaitingCallByID(ctx, run.ResumeWaitingCallID)
	if err != nil || !found || waiting == nil {
		return err
	}
	if waiting.Status != agentdto.WaitingCallStatusResuming || waiting.RunID != run.ID || waiting.ResumeEpoch != run.ResumeEpoch {
		return nil
	}
	serialized, _ := json.Marshal(rawMessages)
	if !strings.Contains(string(serialized), waiting.StageKey()) {
		return nil
	}
	now := time.Now().UTC()
	if waiting.InjectedAt == nil {
		// 注入证据以带阶段标识的有效会话快照为准；先持久待确认标记，避免快照事件乱序丢失消费。
		state.PendingConsumeWaitingCallID = waiting.ID
		_, txErr := s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, dbRun *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
			fresh, parseErr := parseRunState(dbRun.StateJSON)
			if parseErr != nil {
				return nil, parseErr
			}
			fresh.PendingConsumeWaitingCallID = waiting.ID
			return map[string]any{"state_json": encodeRunState(fresh)}, nil
		})
		return txErr
	}
	consumed := false
	_, txErr := s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, dbRun *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		ok, markErr := tx.MarkWaitingCallConsumed(ctx, waiting.ID, waiting.FormID, waiting.FormVersion, waiting.ResumeEpoch, now)
		if markErr != nil {
			return nil, markErr
		}
		if !ok {
			return nil, errNoop
		}
		consumed = true
		waiting.ConsumedAt = &now
		if _, finErr := s.finalizeWaitingToolCallTx(ctx, tx, fence.RunID, waiting, waiting.ResumeJSON, fence.LeaseEpoch, emit, now); finErr != nil {
			return nil, finErr
		}
		fresh, parseErr := parseRunState(dbRun.StateJSON)
		if parseErr != nil {
			return nil, parseErr
		}
		fresh.PendingConsumeWaitingCallID = ""
		return map[string]any{"state_json": encodeRunState(fresh)}, nil
	})
	if errors.Is(txErr, errNoop) {
		return nil
	}
	if txErr == nil && consumed {
		state.PendingConsumeWaitingCallID = ""
	}
	return txErr
}

func (s *Service) toolReceiptsForRun(ctx context.Context, runID string) map[string]agentservice.ToolReceipt {
	receipts := map[string]agentservice.ToolReceipt{}
	calls, err := s.store.ListToolCallsByRun(ctx, runID)
	if err != nil {
		return receipts
	}
	for _, call := range calls {
		receipts[call.CallID] = agentservice.ToolReceipt{
			CallID: call.CallID, Name: call.ToolName, Status: call.Status,
			Outcome: call.Outcome, ResultJSON: call.ResultJSON,
		}
	}
	return receipts
}
