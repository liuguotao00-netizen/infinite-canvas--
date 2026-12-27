package application

import (
	"context"
	"strings"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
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
	s.observePendingDeliveriesWithCheck(ctx, time.Now().UTC(), checkActive)
	s.reconcileWaitingAfterAnswer(ctx)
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
		// 有效租约不抢占；过期/空租约才进入抢占（ClaimRunLease 内部条件更新保证单赢家）。
		if run.LeaseOwner != "" && run.LeaseEpoch > 0 && run.LeaseExpiresAt != nil && run.LeaseExpiresAt.After(now) {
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
			check, cancel := context.WithTimeout(ctx, 3*time.Second)
			d := agentdto.ActionDecision{ApprovalID: c.Approval.ID, ProjectID: i.ProjectID, ConversationID: i.ConversationID, Version: i.Version, Digest: i.Digest, Decision: "observe"}
			e = s.store.DecideAction(check, i.UserID, d, "expired", now)
			cancel()
			if e == nil {
				s.finishApprovalWaiting(ctx, &c, "expired", false, "expired", map[string]any{"message": "审批已过期"})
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
	cutoff := time.Now().UTC().Add(-s.cfg.RunRetention)
	runs, err := s.store.ListTerminalRunsBefore(ctx, cutoff, 200)
	if err != nil {
		if s.metrics != nil && s.metrics.AgentCleanup != nil {
			s.metrics.AgentCleanup.WithLabelValues("error").Inc()
		}
		return
	}
	if len(runs) == 0 {
		return
	}
	ids := make([]string, 0, len(runs))
	for i := range runs {
		ids = append(ids, runs[i].ID)
	}
	if err := s.store.DeleteRunArtifacts(ctx, ids); err != nil {
		if s.metrics != nil && s.metrics.AgentCleanup != nil {
			s.metrics.AgentCleanup.WithLabelValues("error").Inc()
		}
		return
	}
	if err := s.store.ClearRunState(ctx, ids); err != nil {
		s.logger.Warn("clear archived agent run state failed", "err", err)
	}
	if s.metrics != nil && s.metrics.AgentCleanup != nil {
		s.metrics.AgentCleanup.WithLabelValues("ok").Inc()
	}
}
