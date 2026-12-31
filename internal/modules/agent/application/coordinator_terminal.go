package application

import (
	"context"
	"errors"
	"strings"
	"time"

	agentwaiting "mfncanvas/internal/modules/agent/application/waiting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

func (s *Service) emitRunStatus(ctx context.Context, runID, owner string, epoch int64, status, errorCode, message string) error {
	_, err := s.withFencedRunTx(ctx, runID, owner, epoch, func(tx *repository.Store, run *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		return nil, emit(agentdto.EventRunStatus, agentdto.RunStatusPayload{Status: status, Revision: run.Revision + 1, ErrorCode: errorCode, Error: message})
	})
	return err
}

func (s *Service) completeRun(runID, owner string, epoch int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	now := time.Now().UTC()
	parked, requeued := false, false
	parkedStatus := agentdto.RunStatusWaitingInput
	_, err := s.withFencedRunTx(ctx, runID, owner, epoch, func(tx *repository.Store, run *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		state, parseErr := parseRunState(run.StateJSON)
		if parseErr != nil {
			return nil, parseErr
		}
		// 1. 停驻保护（防错杀后台在途任务）：
		// 不仅检查 run.WaitingCallID，还全面检查该 Run 是否存在任何未完成（status=="waiting"）的 WaitingCall。
		// 只要存在任一活跃 waiting，立即将 WaitingCallID 对齐到队首活跃等待行并原子停驻为对应 waiting_* 释放租约，
		// 严禁落入下方 closeRunWaitsAndToolsTx 将后台正常生图任务错标为 tool_deferred(cancelled)！
		nextActive, _, activeErr := s.waitingEng.ActiveWaitingCallsForRun(ctx, waitingStoreAdapter{Store: tx}, runID)
		if activeErr != nil {
			return nil, activeErr
		}
		if nextActive != nil {
			waitStatus := agentwaiting.RunStatusForWaiting(nextActive)
			state.WaitingCallID = nextActive.ID
			state.ActiveTaskIDs = nil
			if err := emit(agentdto.EventRunStatus, agentdto.RunStatusPayload{Status: waitStatus, Revision: run.Revision + 1}); err != nil {
				return nil, err
			}
			if err := emit(agentdto.EventWaitingCall, waitingCallEventPayload(nextActive)); err != nil {
				return nil, err
			}
			parked = true
			parkedStatus = waitStatus
			return map[string]any{
				"status": waitStatus, "waiting_call_id": nextActive.ID,
				"lease_owner": "", "lease_expires_at": nil,
				"state_json": encodeRunState(state), "active_task_id": "",
			}, nil
		}

		// 2. 统一收尾本 epoch 已消费的恢复等待批次，并检查是否存在刚在 Pi 退出极窄窗口内全部变为 ready 未消费的等待行。
		allWaits, listErr := tx.ListWaitingCallsForRun(ctx, runID)
		if listErr != nil {
			return nil, listErr
		}
		var unconsumedReady []*agentmodel.WaitingCall
		var pointerWait *agentmodel.WaitingCall
		pointer := strings.TrimSpace(run.WaitingCallID)
		for i := range allWaits {
			w := &allWaits[i]
			if pointer != "" && w.ID == pointer {
				pointerWait = w
			}
			switch w.Status {
			case agentdto.WaitingCallStatusResuming:
				if w.ResumeEpoch == epoch && w.ConsumedAt != nil {
					ok, finishErr := tx.CompleteWaitingCallResume(ctx, w.ID, w.FormID, w.FormVersion, epoch, now)
					if finishErr != nil {
						return nil, finishErr
					}
					if !ok {
						latest, found, readErr := tx.GetWaitingCallByID(ctx, w.ID)
						if readErr != nil {
							return nil, readErr
						}
						if !found || latest == nil || latest.Status != agentdto.WaitingCallStatusResumed {
							return nil, errors.New("等待调用恢复收尾失败")
						}
					}
					if _, err := s.finalizeWaitingToolCallTx(ctx, tx, runID, w, w.ResumeJSON, epoch, emit, now); err != nil {
						return nil, err
					}
					w.Status = agentdto.WaitingCallStatusResumed
				} else if w.ConsumedAt == nil {
					if w.ResumeEpoch == epoch && w.InjectedAt == nil {
						if _, releaseErr := tx.ReleaseWaitingCallResume(ctx, w.ID, w.FormID, w.FormVersion, epoch, now); releaseErr != nil {
							return nil, releaseErr
						}
					}
					unconsumedReady = append(unconsumedReady, w)
				}
			case agentdto.WaitingCallStatusReady:
				if w.ConsumedAt == nil {
					unconsumedReady = append(unconsumedReady, w)
				}
			}
		}
		if len(unconsumedReady) > 0 {
			headReady := unconsumedReady[0]
			requeued = true
			state.WaitingCallID = headReady.ID
			state.ActiveTaskIDs = nil
			if err := emit(agentdto.EventRunStatus, agentdto.RunStatusPayload{Status: agentdto.RunStatusQueued, Revision: run.Revision + 1}); err != nil {
				return nil, err
			}
			return map[string]any{
				"status": agentdto.RunStatusQueued, "waiting_call_id": headReady.ID,
				"lease_owner": "", "lease_expires_at": nil,
				"state_json": encodeRunState(state), "active_task_id": "",
				"resume_waiting_call_id": "", "resume_epoch": int64(0),
			}, nil
		}
		if pointerWait != nil {
			switch pointerWait.Status {
			case agentdto.WaitingCallStatusResumed:
				state.WaitingCallID = ""
				state.PendingConsumeWaitingCallID = ""
			default:
				return nil, ErrRunClosed
			}
		} else {
			state.WaitingCallID = ""
			state.PendingConsumeWaitingCallID = ""
		}
		if err := closeRunWaitsAndToolsTx(ctx, tx, runID, "run_terminal", now, emit); err != nil {
			return nil, err
		}
		if err := emit(agentdto.EventRunStatus, agentdto.RunStatusPayload{Status: agentdto.RunStatusCompleted, Revision: run.Revision + 1}); err != nil {
			return nil, err
		}
		// 只发布成功终态的独立展示字段；不要把建议再塞进消息的 state 字符串。
		state.ActiveTaskIDs = nil
		suggestions := state.Suggestions
		state.Suggestions = nil
		payload := agentdto.RunCompletedPayload{Text: state.FinalText, State: encodeRunState(state), Suggestions: suggestions}
		state.Suggestions = suggestions
		if err := emit(agentdto.EventRunCompleted, payload); err != nil {
			return nil, err
		}
		return map[string]any{
			"status": agentdto.RunStatusCompleted, "completed_at": now, "active_task_id": "",
			"state_json": encodeRunState(state), "waiting_call_id": "", "resume_waiting_call_id": "", "resume_epoch": int64(0),
		}, nil
	})
	if err == nil && parked {
		s.recordRunMetric(parkedStatus)
		cpCtx, cpCancel := context.WithTimeout(context.Background(), 5*time.Second)
		if run, found, _ := s.store.GetRun(cpCtx, runID); found && run != nil {
			s.refreshProjectCheckpoint(cpCtx, run.UserID, run.ProjectID, run.ConversationID)
		}
		cpCancel()
		return nil
	}
	if err == nil && requeued {
		if s.metrics != nil && s.metrics.AgentRunTransitions != nil {
			s.metrics.AgentRunTransitions.WithLabelValues("requeued").Inc()
		}
		s.scheduleResumeRun(runID)
		return nil
	}
	if err == nil && s.metrics != nil && s.metrics.AgentRunTransitions != nil {
		s.metrics.AgentRunTransitions.WithLabelValues("completed").Inc()
	}
	if err == nil {
		s.releaseRunCaches(runID)
		cpCtx, cpCancel := context.WithTimeout(context.Background(), 5*time.Second)
		if run, found, _ := s.store.GetRun(cpCtx, runID); found && run != nil {
			s.refreshProjectCheckpoint(cpCtx, run.UserID, run.ProjectID, run.ConversationID)
		}
		cpCancel()
	}
	return err
}

func (s *Service) failRun(runID, owner string, epoch int64, code, message string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	code = kernel.FirstNonEmpty(code, "agent_failed")
	message = sanitizeAgentError(message)
	now := time.Now().UTC()
	var activeTaskIDs []string
	var activeTaskUserID string
	_, err := s.withFencedRunTx(ctx, runID, owner, epoch, func(tx *repository.Store, run *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		activeTaskUserID = run.UserID
		state, parseErr := parseRunState(run.StateJSON)
		if parseErr != nil {
			// state_json 损坏时仍允许 Run 收敛为 failed，但保留原始 state_json 供排障，绝不静默归零覆写。
			s.logger.Warn("corrupted state_json preserved during failRun", "run_id", runID, "err", parseErr)
			activeTaskIDs = collectActiveTaskIDs(nil, run.ActiveTaskID)
		} else {
			activeTaskIDs = collectActiveTaskIDs(state, run.ActiveTaskID)
			state.ActiveTaskIDs = nil
			state.LastErrorCode = code
			state.LastErrorMessage = message
		}
		if err := closeRunWaitsAndToolsTx(ctx, tx, runID, "run_failed:"+code, now, emit); err != nil {
			return nil, err
		}
		if err := emit(agentdto.EventRunStatus, agentdto.RunStatusPayload{Status: agentdto.RunStatusFailed, Revision: run.Revision + 1, ErrorCode: code, Error: message}); err != nil {
			return nil, err
		}
		if err := emit(agentdto.EventRunFailed, agentdto.RunErrorPayload{Code: code, Error: message}); err != nil {
			return nil, err
		}
		updates := map[string]any{
			"status": agentdto.RunStatusFailed, "error_code": code, "error": message,
			"completed_at": now, "active_task_id": "",
			"lease_owner": "", "lease_expires_at": nil,
			"waiting_call_id": "", "resume_waiting_call_id": "", "resume_epoch": int64(0),
		}
		if parseErr == nil {
			updates["state_json"] = encodeRunState(state)
		}
		return updates, nil
	})
	_ = activeTaskUserID
	_ = activeTaskIDs
	if err == nil && s.mediaBatch != nil {
		s.mediaBatch.Runner().CloseAfterStop(ctx, runID)
	}
	if err == nil && s.metrics != nil && s.metrics.AgentRunTransitions != nil {
		s.metrics.AgentRunTransitions.WithLabelValues("failed").Inc()
	}
	if err == nil {
		s.releaseRunCaches(runID)
	}
	return err
}

func sanitizeAgentError(message string) string {
	message = strings.TrimSpace(message)
	if message == "" {
		return "Agent 执行失败"
	}
	if len([]rune(message)) > 500 {
		message = string([]rune(message)[:500])
	}
	// 移除 URL userinfo 与常见凭据片段。
	if strings.Contains(strings.ToLower(message), "bearer ") || strings.Contains(strings.ToLower(message), "api_key") || strings.Contains(strings.ToLower(message), "apikey") {
		return "Agent 执行失败"
	}
	return message
}

func (s *Service) CancelRun(ctx context.Context, userID, runID string) (*agentdto.RunSnapshot, error) {
	run, found, err := s.store.GetRunForUser(ctx, userID, runID)
	if err != nil {
		return nil, err
	}
	if !found || run == nil {
		return nil, kernel.NotFound("Run 不存在")
	}
	if agentservice.IsTerminalStatus(run.Status) {
		snapshot, snapErr := s.snapshotWithProjection(ctx, run)
		if snapErr != nil {
			return nil, snapErr
		}
		return &snapshot, nil
	}
	now := time.Now().UTC()
	latestUsages, _ := s.store.ContextUsagesUpTo(ctx, runID, 1<<62)
	_, err = s.withFencedRunTx(ctx, runID, "", 0, func(tx *repository.Store, row *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		state, parseErr := parseRunState(row.StateJSON)
		if parseErr != nil {
			s.logger.Warn("corrupted state_json preserved during CancelRun", "run_id", runID, "err", parseErr)
		} else {
			state.ActiveTaskIDs = nil
		}
		// 取消的失效必须在终态关闭前落库；没有有效尝试时不虚构步骤。
		for _, record := range latestUsages {
			payload := record.Payload
			if payload.Scope == agentdto.ContextUsageScopeModelInput && payload.State == agentdto.ContextUsageStateAvailable && payload.Step > 0 && payload.Attempt > 0 {
				if err := emit(agentdto.EventContextUsage, agentservice.NewModelInputInvalidated(payload.Step, payload.Attempt, "cancelled")); err != nil {
					return nil, err
				}
			}
			if payload.Scope == agentdto.ContextUsageScopeSession && payload.State == agentdto.ContextUsageStateAvailable {
				if err := emit(agentdto.EventContextUsage, agentservice.NewSessionInvalidated("cancelled")); err != nil {
					return nil, err
				}
			}
		}
		if err := closeRunWaitsAndToolsTx(ctx, tx, runID, "run_cancelled", now, emit); err != nil {
			return nil, err
		}
		if err := emit(agentdto.EventRunStatus, agentdto.RunStatusPayload{Status: agentdto.RunStatusCancelled, Revision: row.Revision + 1}); err != nil {
			return nil, err
		}
		if err := emit(agentdto.EventRunCancelled, agentdto.RunErrorPayload{Code: "cancelled", Error: "用户取消"}); err != nil {
			return nil, err
		}
		updates := map[string]any{
			"status": agentdto.RunStatusCancelled, "completed_at": now, "active_task_id": "",
			"lease_owner": "", "lease_expires_at": nil,
			"waiting_call_id": "", "resume_waiting_call_id": "", "resume_epoch": int64(0),
		}
		if parseErr == nil {
			updates["state_json"] = encodeRunState(state)
		}
		return updates, nil
	})
	if err != nil {
		if errors.Is(err, ErrRunClosed) {
			fresh, ok, getErr := s.store.GetRunForUser(ctx, userID, runID)
			if getErr != nil || !ok {
				return nil, kernel.NotFound("Run 不存在")
			}
			snapshot, snapErr := s.snapshotWithProjection(ctx, fresh)
			if snapErr != nil {
				return nil, snapErr
			}
			return &snapshot, nil
		}
		return nil, err
	}
	// 先 CAS 取消并落 run_cancelled，再停 Node 进程并取消批次未提交项；
	// 停止语义：绝不调用 CancelTask 杀死已提交的画布媒体任务，由观察器/恢复 Worker 静默完成画布回写。
	s.releaseRunCaches(runID)
	cancelRunnerSession(s.ports.Runtime.Processes, runID)
	if s.mediaBatch != nil {
		s.mediaBatch.Runner().CloseAfterStop(ctx, runID)
	}
	s.recordRunMetric("cancelled")
	fresh, ok, err := s.store.GetRunForUser(ctx, userID, runID)
	if err != nil {
		return nil, err
	}
	if !ok || fresh == nil {
		return nil, kernel.NotFound("Run 不存在")
	}
	snapshot, snapErr := s.snapshotWithProjection(ctx, fresh)
	if snapErr != nil {
		return nil, snapErr
	}
	return &snapshot, nil
}
