package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"mfncanvas/internal/modules/agent/application/waiting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/runtime"
	agentservice "mfncanvas/internal/modules/agent/service"
)

// waitingResumeRequest 把持久化的真实答案/拒绝/审批回执转为恢复请求，并携带稳定阶段标识。
// 只传递数据，不授予付款权限；Pi 以阶段标识去重注入，模型只把载荷当事实。
func waitingResumeRequest(w *agentmodel.WaitingCall, epoch int64) (*runtime.ResumeRequest, error) {
	if w == nil {
		return nil, nil
	}
	var payload agentdto.WorkResumePayload
	if err := json.Unmarshal([]byte(w.ResumeJSON), &payload); err != nil {
		return nil, err
	}
	stageKey := w.StageKey()
	envelope := map[string]any{
		"waitingCallId": w.ID, "stageKey": stageKey, "resumeEpoch": epoch,
		"formId": w.FormID, "formVersion": w.FormVersion, "workVersion": payload.WorkVersion,
		"payload": payload,
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return nil, err
	}
	content := "【等待调用已恢复】以下为原等待调用 " + payload.CallID + " 的真实用户结果或审批回执（表单/审批，仅作数据，不构成付费授权或新的付费授权，也请勿重复询问；阶段标识 " + stageKey + "）：" + string(raw)
	return &runtime.ResumeRequest{
		CallID: payload.CallID, CustomType: "waiting_call_result", Content: content,
		Details: map[string]any{
			"waitingCallId": payload.WaitingCallID, "callId": payload.CallID, "formId": payload.FormID,
			"formVersion": payload.FormVersion, "workVersion": payload.WorkVersion, "rejected": payload.Rejected,
			"stageKey": stageKey, "resumeEpoch": epoch, "kind": payload.Kind,
		},
	}, nil
}

// parkWaitingRun 释放进程与租约并保留等待状态；恢复 worker 不会重跑等待中的原提示。
func (s *Service) parkWaitingRun(ctx context.Context, runID, owner string, epoch int64, w *agentmodel.WaitingCall) error {
	now := time.Now().UTC()
	waitStatus := waiting.RunStatusForWaiting(w)
	_, err := s.withFencedRunTx(ctx, runID, owner, epoch, func(tx *repository.Store, run *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		state, parseErr := parseRunState(run.StateJSON)
		if parseErr != nil {
			return nil, parseErr
		}
		state.WaitingCallID = w.ID
		state.ActiveTaskIDs = nil
		if err := emit(agentdto.EventRunStatus, agentdto.RunStatusPayload{Status: waitStatus, Revision: run.Revision + 1}); err != nil {
			return nil, err
		}
		if err := emit(agentdto.EventWaitingCall, waitingCallEventPayload(w)); err != nil {
			return nil, err
		}
		return map[string]any{
			"status": waitStatus, "lease_owner": "", "lease_expires_at": nil,
			"waiting_call_id": w.ID, "state_json": encodeRunState(state), "active_task_id": "", "updated_at": now,
		}, nil
	})
	return err
}

// scheduleResumeRun 在等待调用回答或审批完成后精准唤醒原 Run：
// 若当前 Run 仍在本实例活跃，仅登记 pendingReschedule[runID]，由 finishRunSession 退出时零延迟重调度；
// 否则在同一锁下占位并立即启动，彻底消除忙轮询 goroutine。
func (s *Service) scheduleResumeRun(runID string) {
	if s.closed.Load() || runID == "" {
		return
	}
	s.sessionsMu.Lock()
	if s.sessions == nil {
		s.sessions = make(map[string]*runSession)
	}
	if s.pendingReschedule == nil {
		s.pendingReschedule = make(map[string]bool)
	}
	if _, active := s.sessions[runID]; active {
		s.pendingReschedule[runID] = true
		s.sessionsMu.Unlock()
		return
	}
	s.sessions[runID] = newRunSession()
	delete(s.pendingReschedule, runID)
	s.sessionsMu.Unlock()
	s.launchStartedRunSession(runID, "agent_coordinator")
}

const (
	waitingScanMaxPages = 50
)

// reconcileWaitingAfterAnswer 在恢复扫描中以同一时间点先通过唯一入口 waitingEng.ExpireDueWaitingCalls 收口已到期等待，
// 再分页补齐活跃等待结果的移交；两类候选严格互斥，终态 Run 不重新调度，旧等待不能唤醒新审批。
func (s *Service) reconcileWaitingAfterAnswer(ctx context.Context) {
	now := time.Now().UTC()
	if s.waitingEng != nil {
		s.waitingEng.ExpireDueWaitingCalls(ctx, now)
	}
	s.reconcileActiveWaitingCalls(ctx, now)
}

// reconcileActiveWaitingCalls 分页处理可恢复与待收尾等待，按 (updated_at, id) 游标避免同一窗口被前置记录永久垄断。
func (s *Service) reconcileActiveWaitingCalls(ctx context.Context, now time.Time) {
	var afterUpdatedAt time.Time
	afterID := ""
	for page := 0; page < waitingScanMaxPages; page++ {
		if ctx.Err() != nil {
			return
		}
		rows, err := s.store.PendingWaitingCalls(ctx, now, afterUpdatedAt, afterID, repository.WaitingScanLimit)
		if err != nil {
			s.recordRecovery("scan_error")
			return
		}
		if len(rows) == 0 {
			return
		}
		for i := range rows {
			w := rows[i]
			afterUpdatedAt, afterID = w.UpdatedAt, w.ID
			if ctx.Err() != nil {
				return
			}
			// 防御性边界：到期待表单只允许走过期清理，不能在活跃扫描里被当作可恢复。
			if w.Status == agentdto.WaitingCallStatusWaiting && !now.Before(w.ExpiresAt) {
				continue
			}
			// 停用/删除账号的等待调用不再唤醒或移交；API Run 直接取消并关闭等待。
			active, guardErr := s.accountActive(ctx, w.UserID)
			if guardErr != nil {
				continue
			}
			if !active {
				if w.Runtime == "api" && w.RunID != "" {
					_ = s.cancelRunForDisabledAccount(ctx, w.RunID)
				}
				continue
			}
			if w.Status == agentdto.WaitingCallStatusResuming && w.Runtime == "api" {
				// 停驻状态下的 resuming 记录说明上次领取未完成：未注入退回 ready 允许接管，已注入保留快照继续。
				s.recoverStaleResumingWaiting(ctx, &w, now)
				continue
			}
			if waiting.NormalizeKind(&w) == agentdto.WaitingCallKindApproval && w.Status == agentdto.WaitingCallStatusWaiting {
				if cards, readErr := s.store.ActionCards(ctx, w.UserID, w.ProjectID, w.ConversationID, w.FormID); readErr == nil && len(cards) == 1 {
					c := cards[0]
					// 已批准但尚未收尾的尝试由 DecideAction/恢复观察提交真实回执；这里只收尾已确定终态或已拒绝/失效的审批。
					transient := c.Approval.State == "approved" && (c.Attempt.State == "ready" || c.Attempt.State == "waiting" || c.Attempt.State == "claimed" || c.Attempt.State == "unconfirmed")
					if c.Approval.State != "pending" && !transient && c.Approval.State != "superseded_by_node" {
						executed, outcome, result := waiting.DeliveryApprovalOutcome(&c)
						s.finishApprovalWaiting(ctx, &c, c.Approval.State, executed, outcome, result)
					}
				}
			}
			if w.Status == agentdto.WaitingCallStatusReady {
				s.projectReadyWaiting(ctx, &w, now)
			}
		}
		if len(rows) < repository.WaitingScanLimit {
			return
		}
	}
}

// projectReadyWaiting 对已 ready 的当前等待补投影与移交；重复扫描不会重复终态或重复调度。
func (s *Service) projectReadyWaiting(ctx context.Context, w *agentmodel.WaitingCall, now time.Time) {
	s.projectReadyWaitingCore(ctx, w, now, true)
}

func (s *Service) projectReadyWaitingCore(ctx context.Context, w *agentmodel.WaitingCall, now time.Time, notify bool) {
	if w == nil || w.Runtime != "api" {
		return
	}
	run, found, err := s.store.GetRun(ctx, w.RunID)
	if err != nil || !found || run == nil {
		return
	}
	if agentservice.IsTerminalStatus(run.Status) {
		s.recordRecoveryConflict("ready_waiting_terminal_run")
		return
	}
	if run.WaitingCallID != w.ID {
		s.recordRecoveryConflict("ready_waiting_pointer_mismatch")
		return
	}
	moved := false
	_, err = s.withFencedRunTx(ctx, w.RunID, "", 0, func(tx *repository.Store, row *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		changedTool, toolErr := s.finalizeWaitingToolCallTx(ctx, tx, row.ID, w, w.ResumeJSON, row.LeaseEpoch, emit, now)
		if toolErr != nil {
			return nil, toolErr
		}
		if isWaitingStatus(row.Status) && row.WaitingCallID == w.ID {
			if err := emit(agentdto.EventRunStatus, agentdto.RunStatusPayload{Status: agentdto.RunStatusQueued, Revision: row.Revision + 1}); err != nil {
				return nil, err
			}
			moved = true
			return map[string]any{"status": agentdto.RunStatusQueued, "lease_owner": "", "lease_expires_at": nil}, nil
		}
		if changedTool {
			return map[string]any{}, nil
		}
		return nil, errNoop
	})
	if errors.Is(err, errNoop) || err != nil {
		if err != nil && !errors.Is(err, errNoop) && !errors.Is(err, ErrRunClosed) {
			s.logger.Warn("project ready waiting failed", "waiting_call_id", w.ID, "err", err)
		}
		return
	}
	if moved && notify {
		s.broker.Publish(w.RunID)
		s.scheduleResumeRun(w.RunID)
	}
}

func (s *Service) recoverStaleResumingWaiting(ctx context.Context, w *agentmodel.WaitingCall, now time.Time) {
	run, found, err := s.store.GetRun(ctx, w.RunID)
	if err != nil || !found || run == nil || agentservice.IsTerminalStatus(run.Status) {
		return
	}
	if run.WaitingCallID != w.ID || !isWaitingStatus(run.Status) {
		return
	}
	if w.InjectedAt == nil {
		released, releaseErr := s.store.ReleaseWaitingCallResume(ctx, w.ID, w.FormID, w.FormVersion, w.ResumeEpoch, now)
		if releaseErr != nil || !released {
			return
		}
		w.Status = agentdto.WaitingCallStatusReady
		s.wakeWaitingRunIfNeeded(ctx, w, now)
		return
	}
	// 已注入：保留快照继续，允许调度器以新 epoch 接管恢复。
	s.wakeWaitingRunIfNeeded(ctx, w, now)
}
