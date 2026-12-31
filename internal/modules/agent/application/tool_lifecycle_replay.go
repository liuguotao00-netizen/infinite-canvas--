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

// settlePreviousResumeTx 在同一事务内确认上一恢复等待批次均已消费并统一收尾为 resumed，再登记新的等待 B。
func (s *Service) settlePreviousResumeTx(ctx context.Context, tx *repository.Store, run *agentdto.AgentRun, state *runState, emit func(string, any) error, now time.Time) (map[string]any, error) {
	updates := map[string]any{}
	if run == nil || (strings.TrimSpace(run.ResumeWaitingCallID) == "" && run.ResumeEpoch == 0) {
		return updates, nil
	}
	var batch []agentmodel.WaitingCall
	if run.ResumeEpoch > 0 {
		loaded, listErr := tx.ListResumingWaitingCallsForEpoch(ctx, run.ID, run.ResumeEpoch)
		if listErr != nil {
			return nil, listErr
		}
		batch = loaded
	}
	if len(batch) == 0 && strings.TrimSpace(run.ResumeWaitingCallID) != "" {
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
		batch = []agentmodel.WaitingCall{*waiting}
	}
	if len(batch) == 0 {
		updates["resume_waiting_call_id"] = ""
		updates["resume_epoch"] = int64(0)
		if state != nil {
			state.PendingConsumeWaitingCallID = ""
		}
		return updates, nil
	}
	allSettled := true
	for i := range batch {
		w := &batch[i]
		if w.Status == agentdto.WaitingCallStatusResuming && w.ConsumedAt != nil {
			ok, completeErr := tx.CompleteWaitingCallResume(ctx, w.ID, w.FormID, w.FormVersion, w.ResumeEpoch, now)
			if completeErr != nil {
				return nil, completeErr
			}
			if ok {
				if _, finalizeErr := s.finalizeWaitingToolCallTx(ctx, tx, run.ID, w, w.ResumeJSON, run.LeaseEpoch, emit, now); finalizeErr != nil {
					return nil, finalizeErr
				}
			}
			continue
		}
		if w.Status == agentdto.WaitingCallStatusResumed || w.Status == agentdto.WaitingCallStatusCancelled || w.Status == agentdto.WaitingCallStatusExpired {
			continue
		}
		allSettled = false
	}
	if allSettled {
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
func projectWaitingDeferredTx(ctx context.Context, tx *repository.Store, runID string, w *agentmodel.WaitingCall, code, reason, userTaskID string, emit func(string, any) error, now time.Time) (bool, error) {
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
	// superseded_by_node 契约要求必带真实 userTaskId；缺失时保持 pending(needs_review) 待核对，不发非法 deferred 事件。
	if code == agentdto.ToolDeferredSupersededByNode && strings.TrimSpace(userTaskID) == "" {
		return false, nil
	}
	required := agentservice.NormalizeDeferredRequiredAction("", code)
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

// consumeResumeWaitingIfNeeded 在后续模型步持久记录中确认恢复载荷（支持单条与同批多条就绪回执）已消费：
// 先要求请求历史包含稳定阶段标识；若快照尚未到达则记录待确认，快照到达后补消费；
// 已注入则由 CAS 标记 consumed 并投影等待调用终态，所有写入严格绑定不可变 RunLeaseFence。
func (s *Service) consumeResumeWaitingIfNeeded(ctx context.Context, fence agentdto.RunLeaseFence, run *agentdto.AgentRun, state *runState, rawMessages []json.RawMessage) error {
	if !fence.Valid() {
		return ErrStaleLease
	}
	if run == nil || (strings.TrimSpace(run.ResumeWaitingCallID) == "" && run.ResumeEpoch == 0) {
		return nil
	}
	var batch []agentmodel.WaitingCall
	if run.ResumeEpoch > 0 {
		loaded, listErr := s.store.ListResumingWaitingCallsForEpoch(ctx, run.ID, run.ResumeEpoch)
		if listErr != nil {
			return listErr
		}
		batch = loaded
	}
	if len(batch) == 0 && strings.TrimSpace(run.ResumeWaitingCallID) != "" {
		waiting, found, err := s.store.GetWaitingCallByID(ctx, run.ResumeWaitingCallID)
		if err != nil || !found || waiting == nil {
			return err
		}
		if waiting.Status == agentdto.WaitingCallStatusResuming && waiting.RunID == run.ID && waiting.ResumeEpoch == run.ResumeEpoch {
			batch = []agentmodel.WaitingCall{*waiting}
		}
	}
	if len(batch) == 0 {
		return nil
	}
	serialized, _ := json.Marshal(rawMessages)
	rawText := string(serialized)
	anyMissingInject := false
	for i := range batch {
		// 当快照已证明注入（InjectedAt != nil）时，即使后续 Compaction 压缩掉了早期消息里的原始 StageKey，
		// 也允许直接推进 ConsumedAt，彻底消除压缩引发的 resuming 状态死锁；
		// 仅在尚未收到快照注入证明时要求模型请求历史包含原始 StageKey。
		if batch[i].InjectedAt == nil {
			if !strings.Contains(rawText, batch[i].StageKey()) {
				return nil
			}
			anyMissingInject = true
		}
	}
	now := time.Now().UTC()
	anchorID := batch[0].ID
	if anyMissingInject {
		// 注入证据以带阶段标识的有效会话快照为准；先持久待确认标记，避免快照事件乱序丢失消费。
		state.PendingConsumeWaitingCallID = anchorID
		_, txErr := s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, dbRun *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
			fresh, parseErr := parseRunState(dbRun.StateJSON)
			if parseErr != nil {
				return nil, parseErr
			}
			fresh.PendingConsumeWaitingCallID = anchorID
			return map[string]any{"state_json": encodeRunState(fresh)}, nil
		})
		return txErr
	}
	consumedAny := false
	_, txErr := s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, dbRun *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		for i := range batch {
			w := &batch[i]
			ok, markErr := tx.MarkWaitingCallConsumed(ctx, w.ID, w.FormID, w.FormVersion, w.ResumeEpoch, now)
			if markErr != nil {
				return nil, markErr
			}
			if ok {
				consumedAny = true
				w.ConsumedAt = &now
				if _, finErr := s.finalizeWaitingToolCallTx(ctx, tx, fence.RunID, w, w.ResumeJSON, fence.LeaseEpoch, emit, now); finErr != nil {
					return nil, finErr
				}
			}
		}
		if !consumedAny {
			return nil, errNoop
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
	if txErr == nil && consumedAny {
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
