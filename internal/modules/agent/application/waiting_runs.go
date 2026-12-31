package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/modules/agent/application/waiting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/runtime"
	agentservice "mfncanvas/internal/modules/agent/service"
)

// multiWaitingResumeRequest 将同 Run 一批已就绪等待回执（1 条或多条）统一经 waiting.BuildMultiResumeEnvelope 构造为 Pi 恢复注入请求。
func multiWaitingResumeRequest(calls []agentmodel.WaitingCall, epoch int64) (*runtime.ResumeRequest, error) {
	if len(calls) == 0 {
		return nil, nil
	}
	env, err := waiting.BuildMultiResumeEnvelope(calls, epoch)
	if err != nil || env == nil {
		return nil, err
	}
	return &runtime.ResumeRequest{
		CallID:     env.CallID,
		CustomType: env.CustomType,
		Content:    env.Content,
		Details:    env.Details,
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
			if waiting.NormalizeKind(&w) == agentdto.WaitingCallKindMediaBatch && w.Status == agentdto.WaitingCallStatusWaiting && w.Runtime == "api" && strings.TrimSpace(w.BatchID) != "" {
				// 兜底自愈：若批量媒体在登记 WaitingCall 后激活失败/崩溃或批次已落 done 却漏推等待行，避免 Run 卡死 waiting_media 6 小时。
				if batch, found, bErr := s.store.GetMediaBatch(ctx, w.BatchID); bErr == nil {
					if found && batch != nil && batch.Phase == agentdto.MediaBatchPhaseDone {
						s.wakeRunAfterMediaBatch(ctx, batch, "orphan_done_recovered")
						continue
					}
					if !found || (batch != nil && batch.Phase == agentdto.MediaBatchPhaseApproval) {
						hasCard := false
						if batch != nil && strings.TrimSpace(batch.ApprovalID) != "" {
							if cards, cErr := s.store.ActionCards(ctx, w.UserID, w.ProjectID, w.ConversationID, batch.ApprovalID); cErr == nil && len(cards) > 0 {
								hasCard = true
							}
						}
						if !hasCard {
							if run, rFound, rErr := s.store.GetRun(ctx, w.RunID); rErr == nil && rFound && run != nil &&
								(run.LeaseExpiresAt == nil || !run.LeaseExpiresAt.After(now)) {
								if batch != nil {
									_, _ = s.store.UpdateMediaBatchCAS(ctx, batch.ID, batch.Revision, map[string]any{
										"phase":      agentdto.MediaBatchPhaseDone,
										"updated_at": now,
									})
									batch.Phase = agentdto.MediaBatchPhaseDone
									s.wakeRunAfterMediaBatch(ctx, batch, "orphan_unactivated_recovered")
								}
								continue
							}
						}
					}
				}
			}
			if w.Status == agentdto.WaitingCallStatusReady {
				s.projectReadyWaitingCore(ctx, &w, now, true)
			}
		}
		if len(rows) < repository.WaitingScanLimit {
			return
		}
	}
}

// projectReadyWaitingCore 对已 ready 的等待补投影工具终态，并在同 Run 全部活跃 waiting 均完成时移交转 queued。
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
	moved := false
	_, err = s.withFencedRunTx(ctx, w.RunID, "", 0, func(tx *repository.Store, row *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		changedTool, toolErr := s.finalizeWaitingToolCallTx(ctx, tx, row.ID, w, w.ResumeJSON, row.LeaseEpoch, emit, now)
		if toolErr != nil {
			return nil, toolErr
		}
		decision, decErr := s.waitingEng.DecideRunWakeUpTx(ctx, waitingStoreAdapter{Store: tx}, row.ID, row.Status, row.WaitingCallID)
		if decErr != nil {
			return nil, decErr
		}
		if decision.ShouldWake {
			if err := emit(agentdto.EventRunStatus, agentdto.RunStatusPayload{Status: agentdto.RunStatusQueued, Revision: row.Revision + 1}); err != nil {
				return nil, err
			}
			moved = true
			updates := map[string]any{
				"status":           agentdto.RunStatusQueued,
				"waiting_call_id":  decision.NextWaitingID,
				"active_task_id":   "",
				"lease_owner":      "",
				"lease_expires_at": nil,
			}
			if freshState, parseErr := parseRunState(row.StateJSON); parseErr == nil && freshState != nil {
				freshState.WaitingCallID = decision.NextWaitingID
				if decision.ClearActiveList {
					freshState.ActiveTaskIDs = nil
				}
				updates["state_json"] = encodeRunState(freshState)
			}
			return updates, nil
		}
		// 同 Run 仍有未完成兄弟等待：仅在指针或状态偏移时修正指向队首活跃等待，绝不提前唤醒。
		if decision.NextWaitingID != "" && (row.WaitingCallID != decision.NextWaitingID || (decision.NextRunStatus != "" && decision.NextRunStatus != row.Status)) {
			updates := map[string]any{
				"waiting_call_id": decision.NextWaitingID,
				"active_task_id":  decision.NextActiveTask,
			}
			if decision.NextRunStatus != "" && decision.NextRunStatus != row.Status {
				updates["status"] = decision.NextRunStatus
			}
			if freshState, parseErr := parseRunState(row.StateJSON); parseErr == nil && freshState != nil {
				freshState.WaitingCallID = decision.NextWaitingID
				if decision.ClearActiveList {
					freshState.ActiveTaskIDs = nil
				}
				updates["state_json"] = encodeRunState(freshState)
			}
			return updates, nil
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
	if !isWaitingStatus(run.Status) {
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
