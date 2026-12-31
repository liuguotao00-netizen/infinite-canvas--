package application

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"mfncanvas/internal/modules/agent/application/mediabatch"
	"mfncanvas/internal/modules/agent/application/payment"
	"mfncanvas/internal/modules/agent/application/stuckguard"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/database"
)

// RunRecoveryWorker 周期扫描 queued/running Run，并按 DB 租约抢占恢复（多实例单赢家）。
func (s *Service) RunRecoveryWorker(ctx context.Context) error {
	s.scanActiveRuns(ctx)
	interval := s.cfg.RecoveryInterval
	if interval <= 0 {
		interval = 15 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			s.scanActiveRuns(ctx)
		}
	}
}

func (s *Service) newAccountActiveCache(ctx context.Context) func(userID string) (bool, error) {
	cache := make(map[string]bool)
	return func(userID string) (bool, error) {
		key := strings.TrimSpace(userID)
		if active, hit := cache[key]; hit {
			return active, nil
		}
		active, err := s.accountActive(ctx, key)
		if err != nil {
			return false, err
		}
		cache[key] = active
		return active, nil
	}
}

func (s *Service) scanActiveRuns(ctx context.Context) {
	if s.closed.Load() {
		return
	}
	s.refreshActiveRunMetrics(ctx)
	checkActive := s.newAccountActiveCache(ctx)
	// 严格按序：① 唯一过期收口（经 waitingEng.ExpireDueWaitingCalls）+ 活跃等待补投递 → ② 观察在途/已批准媒体交付 → ③ 恢复活跃批量并发媒体 → ④ 抢占活跃 Run 租约。
	s.reconcileWaitingAfterAnswer(ctx)
	s.observePendingDeliveriesWithCheck(ctx, time.Now().UTC(), checkActive)
	if s.mediaBatch != nil {
		s.mediaBatch.Runner().RecoverActiveBatches(ctx)
	}
	runs, err := s.store.ListActiveRuns(ctx, 200)
	if err != nil {
		s.recordRecovery("scan_error")
		s.logger.Warn("agent recovery scan failed", "err", err)
		return
	}
	if s.metrics != nil && s.metrics.WorkerPendingItems != nil {
		s.metrics.WorkerPendingItems.WithLabelValues("agent_runs").Set(float64(len(runs)))
	}
	for i := range runs {
		run := &runs[i]
		// 停用/删除账号后即使进程停止通知丢失，也由恢复扫描重查账号状态并取消，不启动或恢复其运行。
		// 单轮扫描按 userID 内存缓存去重，消除同用户多 Run/多卡片 N+1 查库。
		active, guardErr := checkActive(run.UserID)
		if guardErr != nil {
			s.recordRecovery("scan_error")
			s.logger.Warn("agent recovery account check failed", "run_id", run.ID, "err", guardErr)
			continue
		}
		if !active {
			if err := s.cancelRunForDisabledAccount(ctx, run.ID); err != nil {
				s.logger.Warn("cancel disabled account run failed", "run_id", run.ID, "err", err)
			} else {
				s.recordRecovery("account_disabled")
			}
			continue
		}
		now := time.Now().UTC()
		// 有效租约不抢占，但经独立 stuckguard 子包检查是否陷入“无在途子任务且长时间无实质进展”的静默卡死态。
		if run.LeaseOwner != "" && run.LeaseEpoch > 0 && run.LeaseExpiresAt != nil && run.LeaseExpiresAt.After(now) {
			if st, parseErr := parseRunState(run.StateJSON); parseErr == nil {
				stuckguard.CheckAndTerminate(ctx, stuckguard.CheckInput{
					Run:                 run,
					StateUpdatedAt:      st.UpdatedAt,
					Step:                st.Step,
					HasActiveTasks:      len(st.ActiveTaskIDs) > 0,
					Now:                 now,
					Timeout:             s.cfg.StuckIdleTimeout,
					Logger:              s.logger,
					LatestEventTime:     s.store.LatestEventTime,
					HasPending:          s.store.HasPending,
					HasActiveMediaBatch: s.store.HasActiveMediaBatchForRun,
					TerminateRun:        s.failRun,
					OnTerminated: func(runID string) {
						cancelRunnerSession(s.ports.Runtime.Processes, runID)
						s.recordRecovery("stuck_idle_terminated")
					},
				})
			}
			continue
		}
		// 无当前等待指针却存在活跃等待行的历史/损坏状态：只诊断，不猜测、不抢占。
		if strings.TrimSpace(run.WaitingCallID) == "" {
			if candidates, listErr := s.store.ListWaitingCallsForRun(ctx, run.ID); listErr == nil && len(candidates) > 0 {
				ambiguous := false
				for _, candidate := range candidates {
					if candidate.Status == agentdto.WaitingCallStatusWaiting || candidate.Status == agentdto.WaitingCallStatusReady || candidate.Status == agentdto.WaitingCallStatusResuming {
						ambiguous = true
						break
					}
				}
				if ambiguous {
					s.recordRecoveryConflict("waiting_pointer_missing")
					continue
				}
			}
		}
		s.recordRecovery("attempt")
		s.recoverRun(run.ID)
	}
}

// 恢复仅核对既有任务；不重新运行模型或调用创建端口，未决授权超时直接关闭。
func (s *Service) observePendingDeliveries(ctx context.Context, now time.Time) {
	s.observePendingDeliveriesWithCheck(ctx, now, s.newAccountActiveCache(ctx))
}

func (s *Service) observePendingDeliveriesWithCheck(ctx context.Context, now time.Time, checkActive func(userID string) (bool, error)) {
	cards, e := s.store.RecoveryCards(ctx, now)
	if e != nil {
		s.recordRecovery("scan_error")
		return
	}
	for _, c := range cards {
		if ctx.Err() != nil {
			return
		}
		i := c.Intent
		// 停用/删除账号后不重放 approved+ready 授权，也不补写画布；只取消其 Agent 运行，在途生成任务由任务侧核对原结果。
		active, guardErr := checkActive(i.UserID)
		if guardErr != nil {
			s.recordRecovery("observe_error")
			continue
		}
		if !active {
			if i.Runtime == "api" && i.RunID != "" {
				_ = s.cancelRunForDisabledAccount(ctx, i.RunID)
			}
			continue
		}
		if c.Approval.State == "pending" {
			// 仅关闭无活跃 WaitingCall 的孤立过期审批（写 actor="system"，绝不唤醒 Run 重跑 LLM）。
			check, cancel := context.WithTimeout(ctx, 3*time.Second)
			_, e = s.store.ExpirePendingApprovalTx(check, c.Approval.ID, i.ID, "审批已过期", now)
			cancel()
		} else if c.Attempt.State == agentdto.AttemptStateRunning {
			// 批量媒体批次由 mediaBatch.Runner().RecoverActiveBatches 统一续接；
			// 若批次已终态 done 而尝试仍滞留 running（崩溃窗口），在此幂等补收敛 ActionAttempt 彻底防止画布删除被拦。
			if i.Tool == "generate_media_batch" {
				if batch, found, getErr := s.store.GetMediaBatchByApproval(ctx, c.Approval.ID); getErr == nil && found && batch != nil && batch.Phase == agentdto.MediaBatchPhaseDone {
					items, _ := mediabatch.DecodeItems(batch.ItemsJSON)
					check, cancel := context.WithTimeout(ctx, 5*time.Second)
					if s.mediaBatch != nil {
						s.mediaBatch.FinishBatchApproval(check, batch, items)
					}
					cancel()
				}
				continue
			}
			// 重启后从 Attempt.Receipt 解析真实 taskId 挂回零轮询观察池（若 Run 已取消则仅做静默画布回写）。
			taskID := extractRunningTaskID(c)
			if s.mediaWaiters != nil && taskID != "" {
				if s.mediaWaiters.Watch(c, taskID) {
					s.mediaWaiters.NotifyTaskDone(taskID)
				}
			} else {
				check, cancel := context.WithTimeout(ctx, 5*time.Second)
				_, e = s.observeRunningMediaCard(check, c, taskID)
				cancel()
			}
		} else if c.Approval.State == "approved" && c.Attempt.State == "ready" {
			// 已过期的 approved+ready 仅需快速关单并唤醒 waiting，绝不会发起耗时外部调用，同步处理即可。
			if !c.Approval.ExpiresAt.IsZero() && !now.Before(c.Approval.ExpiresAt) {
				check, cancel := context.WithTimeout(ctx, 3*time.Second)
				d := agentdto.ActionDecision{
					ApprovalID: c.Approval.ID, ProjectID: i.ProjectID, ConversationID: i.ConversationID,
					Version: i.Version, Digest: i.Digest, Decision: "approved", Key: c.Approval.DecisionKey,
				}
				_, e = s.DecideAction(check, i.UserID, d)
				cancel()
			} else {
				// 有界异步并发重放已批准但尚未执行的授权：避免单张 5m 慢重放阻塞恢复主循环。
				s.dispatchApprovedReplay(c)
				continue
			}
		} else if c.Attempt.State == "claimed" || c.Attempt.State == "unconfirmed" {
			check, cancel := context.WithTimeout(ctx, 3*time.Second)
			d := agentdto.ActionDecision{ApprovalID: c.Approval.ID, ProjectID: i.ProjectID, ConversationID: i.ConversationID, Version: i.Version, Digest: i.Digest, Decision: "observe", Key: "observe-" + c.Approval.ID}
			_, e = s.DecideAction(check, i.UserID, d)
			cancel()
		}
		if e != nil {
			s.recordRecovery("observe_error")
		}
	}
}

// dispatchApprovedReplay 以有界信号量 + 单 intent 去重在托管 WaitGroup 下异步重放 approved+ready 卡片，
// 槽位满或已在进行中时立即返回，绝不阻塞恢复主循环对其他 Run 与过期审批的扫描。
func (s *Service) dispatchApprovedReplay(card agentdto.ActionCard) {
	if s.closed.Load() {
		return
	}
	intentID := strings.TrimSpace(card.Intent.ID)
	if intentID == "" {
		return
	}
	s.replayingMu.Lock()
	if s.replayingIntents == nil {
		s.replayingIntents = make(map[string]struct{})
	}
	if _, active := s.replayingIntents[intentID]; active {
		s.replayingMu.Unlock()
		return
	}
	s.replayingIntents[intentID] = struct{}{}
	s.replayingMu.Unlock()

	select {
	case s.replaySem <- struct{}{}:
	default:
		s.replayingMu.Lock()
		delete(s.replayingIntents, intentID)
		s.replayingMu.Unlock()
		return
	}
	if !s.spawnManaged("agent_coordinator", func() {
		defer func() {
			<-s.replaySem
			s.replayingMu.Lock()
			delete(s.replayingIntents, intentID)
			s.replayingMu.Unlock()
		}()
		replayCtx, cancel := context.WithTimeout(s.rootCtx, 5*time.Minute)
		defer cancel()
		i := card.Intent
		d := agentdto.ActionDecision{
			ApprovalID:     card.Approval.ID,
			ProjectID:      i.ProjectID,
			ConversationID: i.ConversationID,
			Version:        i.Version,
			Digest:         i.Digest,
			Decision:       "approved",
			Key:            card.Approval.DecisionKey,
		}
		if _, err := s.DecideAction(replayCtx, i.UserID, d); err != nil {
			s.recordRecovery("observe_error")
		}
	}) {
		<-s.replaySem
		s.replayingMu.Lock()
		delete(s.replayingIntents, intentID)
		s.replayingMu.Unlock()
	}
}

// extractRunningTaskID 从持久化 Attempt.Receipt 提取真实上游 taskId，缺失时兜底命令中的 ClientTaskID。
func extractRunningTaskID(card agentdto.ActionCard) string {
	if raw := strings.TrimSpace(card.Attempt.Receipt); raw != "" {
		var receipt map[string]any
		if json.Unmarshal([]byte(raw), &receipt) == nil {
			if taskID := stringValue(receipt["taskId"]); taskID != "" {
				return taskID
			}
		}
	}
	if raw := strings.TrimSpace(card.Intent.Command); raw != "" {
		var cmd payment.Command
		if json.Unmarshal([]byte(raw), &cmd) == nil {
			if taskID := strings.TrimSpace(cmd.Request.ClientTaskID); taskID != "" {
				return taskID
			}
		}
	}
	return ""
}

func (s *Service) refreshActiveRunMetrics(ctx context.Context) {
	if s.metrics == nil || s.metrics.AgentRunsActive == nil {
		return
	}
	counts, err := s.store.CountRunsByStatus(ctx, []string{agentdto.RunStatusQueued, agentdto.RunStatusRunning})
	if err != nil {
		return
	}
	for _, status := range []string{agentdto.RunStatusQueued, agentdto.RunStatusRunning} {
		s.metrics.AgentRunsActive.WithLabelValues(status).Set(float64(counts[status]))
	}
}

// RunCleanupWorker 清理终态 Run 的事件/Pi 会话/工具调用，保留最小审计摘要。
func (s *Service) RunCleanupWorker(ctx context.Context) error {
	s.cleanupOnce(ctx)
	interval := s.cfg.CleanupInterval
	if interval <= 0 {
		interval = time.Hour
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			s.cleanupOnce(ctx)
		}
	}
}

func (s *Service) cleanupOnce(ctx context.Context) {
	if s.store == nil || s.store.DB() == nil {
		return
	}
	// 通过 PostgreSQL 会话级非阻塞咨询锁防多副本并发重复清理历史 Run 产物。
	_, lockErr := database.TryWithAdvisoryLock(ctx, s.store.DB(), "agent-cleanup", func(lockCtx context.Context) error {
		cutoff := time.Now().UTC().Add(-s.cfg.RunRetention)
		runs, err := s.store.ListTerminalRunsBefore(lockCtx, cutoff, 200)
		if err != nil {
			if s.metrics != nil && s.metrics.AgentCleanup != nil {
				s.metrics.AgentCleanup.WithLabelValues("error").Inc()
			}
			return err
		}
		if len(runs) == 0 {
			return nil
		}
		ids := make([]string, 0, len(runs))
		for i := range runs {
			ids = append(ids, runs[i].ID)
		}
		if err := s.store.DeleteRunArtifacts(lockCtx, ids); err != nil {
			if s.metrics != nil && s.metrics.AgentCleanup != nil {
				s.metrics.AgentCleanup.WithLabelValues("error").Inc()
			}
			return err
		}
		if err := s.store.ClearRunState(lockCtx, ids); err != nil {
			s.logger.Warn("clear archived agent run state failed", "err", err)
		}
		if s.metrics != nil && s.metrics.AgentCleanup != nil {
			s.metrics.AgentCleanup.WithLabelValues("ok").Inc()
		}
		return nil
	})
	if lockErr != nil && ctx.Err() == nil {
		s.logger.Warn("agent cleanup worker failed", "err", lockErr)
	}
}
