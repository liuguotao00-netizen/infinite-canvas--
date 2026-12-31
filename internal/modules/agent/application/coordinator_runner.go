package application

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mfncanvas/internal/modules/agent/application/prompting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/runtime"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
)

func (s *Service) launchStartedRunSession(runID, component string) {
	if !s.spawnManaged(component, func() {
		defer s.finishRunSession(runID)
		s.executeRun(s.rootCtx, runID)
	}) {
		s.sessionsMu.Lock()
		delete(s.sessions, runID)
		delete(s.pendingReschedule, runID)
		s.sessionsMu.Unlock()
	}
}

func (s *Service) scheduleRun(runID string) {
	if runID == "" || s.closed.Load() {
		return
	}
	if !s.tryStartRunSession(runID) {
		return
	}
	s.launchStartedRunSession(runID, "agent_coordinator")
}

// recoverRun 由恢复 worker 调用：仅当本实例抢占到租约时才启动进程。
func (s *Service) recoverRun(runID string) {
	if runID == "" || s.closed.Load() {
		return
	}
	if !s.tryStartRunSession(runID) {
		return
	}
	s.launchStartedRunSession(runID, "agent_coordinator")
}

func (s *Service) executeRun(ctx context.Context, runID string) {
	now := time.Now().UTC()
	claimed, ok, err := s.store.ClaimRunLease(ctx, runID, s.cfg.InstanceID, now, s.cfg.LeaseTTL, agentdto.RunStatusRunning)
	if err != nil {
		s.logger.Error("claim agent run lease failed", "run_id", runID, "lease_owner", s.cfg.InstanceID, "err", err)
		s.recordRecovery("error")
		return
	}
	if !ok || claimed == nil {
		return
	}
	if claimed.Status != agentdto.RunStatusRunning {
		return
	}
	active, guardErr := s.accountActive(ctx, claimed.UserID)
	if guardErr != nil {
		s.logger.Warn("check agent account status failed", "run_id", runID, "err", guardErr)
		s.releaseLease(runID, claimed.LeaseEpoch)
		return
	}
	if !active {
		cancelCtx, cancelDisable := context.WithTimeout(ctx, 10*time.Second)
		cancelErr := s.cancelRunForDisabledAccount(cancelCtx, runID)
		cancelDisable()
		if cancelErr != nil {
			s.logger.Warn("cancel disabled account run failed", "run_id", runID, "err", cancelErr)
		}
		return
	}
	if s.metrics != nil && s.metrics.AgentLeaseTakeovers != nil {
		if claimed.LeaseEpoch > 1 {
			s.metrics.AgentLeaseTakeovers.WithLabelValues("takeover").Inc()
		} else {
			s.metrics.AgentLeaseTakeovers.WithLabelValues("acquired").Inc()
		}
	}
	fence := agentdto.RunLeaseFence{RunID: runID, LeaseOwner: claimed.LeaseOwner, LeaseEpoch: claimed.LeaseEpoch}
	runCtx, cancelRun := context.WithTimeout(ctx, s.cfg.RunTimeout)
	leaseLost := atomic.Bool{}
	var bridgeCloseMu sync.Mutex
	var bridgeCloseFn func()
	closeBridge := func() {
		bridgeCloseMu.Lock()
		fn := bridgeCloseFn
		bridgeCloseFn = nil
		bridgeCloseMu.Unlock()
		if fn != nil {
			fn()
		}
	}
	cancelSession := func() {
		leaseLost.Store(true)
		closeBridge()
		if s.ports.Runtime.Processes != nil {
			if proc, exists := s.ports.Runtime.Processes.ActiveSession(runID); exists && proc != nil {
				proc.Cancel()
			}
		}
		cancelRun()
	}
	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		defer observability.RecoverGoroutine("agent_lease_heartbeat", nil)
		ticker := time.NewTicker(s.cfg.LeaseHeartbeat)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				hbCtx, hbCancel := context.WithTimeout(runCtx, 5*time.Second)
				renewed, renewErr := s.store.RenewRunLease(hbCtx, runID, s.cfg.InstanceID, claimed.LeaseEpoch, time.Now().UTC().Add(s.cfg.LeaseTTL), time.Now().UTC())
				if renewErr != nil || !renewed {
					hbCancel()
					cancelSession()
					return
				}
				if s.ports.Runtime.Bridge != nil {
					if bridgeErr := s.ports.Runtime.Bridge.RenewRunSession(hbCtx, runID); bridgeErr != nil {
						s.logger.Warn("renew agent bridge session failed", "run_id", runID, "err", bridgeErr)
					}
				}
				hbCancel()
			}
		}
	}()
	// 退出前必定取消 runCtx、注销单条 Bridge 会话并等待心跳 goroutine 退出回收。
	defer func() {
		closeBridge()
		cancelRun()
		<-heartbeatDone
	}()
	logger := runLogger(s.logger, claimed)

	// 标记 running 并写事件（fenced）。
	if err := s.emitRunStatus(ctx, runID, claimed.LeaseOwner, claimed.LeaseEpoch, agentdto.RunStatusRunning, "", ""); err != nil {
		if errors.Is(err, ErrStaleLease) || errors.Is(err, ErrRunClosed) {
			s.releaseLease(runID, claimed.LeaseEpoch)
			return
		}
		logger.Error("emit running status failed", "err", err)
		s.releaseLease(runID, claimed.LeaseEpoch)
		return
	}
	s.recordRunMetric("running")

	run, state, err := s.loadActiveRunFenced(ctx, fence)
	if err != nil {
		if errors.Is(err, ErrStaleLease) {
			cancelSession()
			s.releaseRunCaches(runID)
			s.recordRecovery("lease_lost")
			return
		}
		if !errors.Is(err, ErrRunClosed) {
			_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, "runtime_load_failed", err.Error())
		}
		s.releaseLease(runID, claimed.LeaseEpoch)
		return
	}
	// 多媒体等待屏障恢复：
	// 1) 若该 Run 下仍存在任何 status=="waiting" 的未完成等待行，立即停驻并释放租约，严禁提前唤醒；
	// 2) 若全部等待均已脱离 waiting，一次性将该 Run 下所有未消费的 ready/resuming 回执全部领取并合并组装进恢复上下文交付 Pi；
	// 3) 任何情况下都不重新执行原始用户提示，也不直接创建付费任务。
	var resumeWaitingBatch []agentmodel.WaitingCall
	nextActive, _, activeWaitErr := s.waitingEng.ActiveWaitingCallsForRun(ctx, nil, runID)
	if activeWaitErr != nil {
		_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, "waiting_call_load_failed", activeWaitErr.Error())
		s.releaseLease(runID, claimed.LeaseEpoch)
		return
	}
	if nextActive != nil {
		if parkErr := s.parkWaitingRun(ctx, runID, claimed.LeaseOwner, claimed.LeaseEpoch, nextActive); parkErr != nil {
			logger.Error("park waiting run failed", "err", parkErr)
			s.releaseLease(runID, claimed.LeaseEpoch)
		}
		return
	}
	pointer := strings.TrimSpace(run.WaitingCallID)
	if pointer != "" {
		waitingCall, hasWaiting, waitErr := s.store.GetWaitingCallByID(ctx, pointer)
		if waitErr != nil {
			_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, "waiting_call_load_failed", waitErr.Error())
			s.releaseLease(runID, claimed.LeaseEpoch)
			return
		}
		if !hasWaiting || waitingCall == nil || waitingCall.RunID != runID {
			s.recordRecoveryConflict("waiting_pointer_invalid")
			_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, "waiting_call_pointer_invalid", "等待调用指针无效")
			s.releaseLease(runID, claimed.LeaseEpoch)
			return
		}
		readyBatch, listReadyErr := s.store.ListUnconsumedReadyWaitingCallsForRun(ctx, runID)
		if listReadyErr != nil {
			_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, "waiting_call_load_failed", listReadyErr.Error())
			s.releaseLease(runID, claimed.LeaseEpoch)
			return
		}
		if len(readyBatch) > 0 {
			claimNow := time.Now().UTC()
			for idx := range readyBatch {
				wc := &readyBatch[idx]
				claimedCall, claimErr := s.store.ClaimWaitingCallResume(ctx, wc.ID, wc.FormID, wc.FormVersion, claimed.LeaseEpoch, claimNow)
				if claimErr != nil {
					_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, "waiting_call_claim_failed", claimErr.Error())
					s.releaseLease(runID, claimed.LeaseEpoch)
					return
				}
				if !claimedCall {
					s.releaseLease(runID, claimed.LeaseEpoch)
					return
				}
				wc.Status = agentdto.WaitingCallStatusResuming
				wc.ResumeEpoch = claimed.LeaseEpoch
			}
			anchor := &readyBatch[0]
			if _, claimStateErr := s.withFencedRunTx(ctx, runID, claimed.LeaseOwner, claimed.LeaseEpoch, func(tx *repository.Store, row *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
				return map[string]any{
					"waiting_call_id":        anchor.ID,
					"resume_waiting_call_id": anchor.ID,
					"resume_epoch":           claimed.LeaseEpoch,
				}, nil
			}); claimStateErr != nil {
				logger.Error("persist resume claim failed", "err", claimStateErr)
				s.releaseLease(runID, claimed.LeaseEpoch)
				return
			}
			resumeWaitingBatch = readyBatch
		} else {
			switch waitingCall.Status {
			case agentdto.WaitingCallStatusWaiting:
				if parkErr := s.parkWaitingRun(ctx, runID, claimed.LeaseOwner, claimed.LeaseEpoch, waitingCall); parkErr != nil {
					logger.Error("park waiting run failed", "err", parkErr)
					s.releaseLease(runID, claimed.LeaseEpoch)
				}
				return
			case agentdto.WaitingCallStatusResuming:
				// 已在先前步骤消费（consumed_at != nil）但尚未 completeRun 收尾
				if completeErr := s.completeRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch); completeErr != nil {
					logger.Error("complete consumed waiting run failed", "err", completeErr)
					s.releaseLease(runID, claimed.LeaseEpoch)
				}
				return
			case agentdto.WaitingCallStatusResumed:
				if completeErr := s.completeRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch); completeErr != nil {
					logger.Error("complete already-resumed waiting run failed", "err", completeErr)
					s.releaseLease(runID, claimed.LeaseEpoch)
				}
				return
			default:
				_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, "waiting_call_closed", "等待调用已关闭")
				s.releaseLease(runID, claimed.LeaseEpoch)
				return
			}
		}
	} else {
		// 无当前指针却存在活跃等待行属于历史/损坏状态：只诊断，不猜测最新记录，不重新唤醒。
		if candidates, listErr := s.store.ListWaitingCallsForRun(ctx, runID); listErr == nil && len(candidates) > 0 {
			for _, candidate := range candidates {
				if candidate.Status == agentdto.WaitingCallStatusWaiting || candidate.Status == agentdto.WaitingCallStatusReady || candidate.Status == agentdto.WaitingCallStatusResuming {
					s.recordRecoveryConflict("waiting_pointer_missing")
					s.releaseLease(runID, claimed.LeaseEpoch)
					return
				}
			}
		}
	}
	if s.ports.Runtime.Processes == nil || s.ports.Runtime.Bridge == nil {
		_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, "runtime_unavailable", "Agent 运行时未配置")
		s.releaseLease(runID, claimed.LeaseEpoch)
		return
	}
	bridgeSession, err := s.ports.Runtime.Bridge.Open(runCtx, fence, s, cancelSession)
	if err != nil {
		_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, "bridge_start_failed", err.Error())
		s.releaseLease(runID, claimed.LeaseEpoch)
		return
	}
	bridgeCloseMu.Lock()
	bridgeCloseFn = bridgeSession.Close
	bridgeCloseMu.Unlock()
	if leaseLost.Load() {
		closeBridge()
		s.releaseRunCaches(runID)
		s.recordRecovery("lease_lost")
		return
	}

	project, err := s.ports.Workspace.Canvas.GetProject(runCtx, run.UserID, run.ProjectID)
	if err != nil {
		_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, "canvas_not_found", "画布不存在或无权访问")
		s.releaseLease(runID, claimed.LeaseEpoch)
		return
	}
	specs, policy, err := s.runtimeToolSpecs(runCtx, run.ID, run.UserID, state, "startup")
	if err != nil {
		_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, "tool_policy_unavailable", "工具配置暂不可用，请稍后重试")
		s.releaseLease(runID, claimed.LeaseEpoch)
		return
	}
	s.logger.Debug("agent runtime tools resolved", "run_id", runID, "policy_revision", policy.Revision, "tool_count", len(specs))
	sessionJSONL, restoreErr := s.latestSessionForRun(runCtx, run)
	if restoreErr != nil {
		_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, "session_restore_failed", "会话快照读取失败，已停止恢复")
		s.releaseLease(runID, claimed.LeaseEpoch)
		return
	}
	systemPromptSections := s.buildSystemPromptSections(runCtx, run, state, project)
	systemPrompt := prompting.JoinPromptSections(systemPromptSections)
	userPromptSections := s.promptBuilder.BuildUserPromptSections(state.Prompt, state.References)
	userPrompt := prompting.JoinPromptSections(userPromptSections)
	systemSpans := prompting.PromptSectionSpans(systemPromptSections)
	userSpans := prompting.PromptSectionSpans(userPromptSections)
	var resumeRequest *runtime.ResumeRequest
	if len(resumeWaitingBatch) > 0 {
		// 恢复原等待调用（支持单条与同批多条就绪回执合并）：只注入真实结果与稳定阶段标识，不重跑原用户提示，不清空会话历史。
		var resumeErr error
		resumeRequest, resumeErr = multiWaitingResumeRequest(resumeWaitingBatch, claimed.LeaseEpoch)
		if resumeErr != nil {
			_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, "waiting_call_resume_invalid", "等待调用结果损坏")
			s.releaseLease(runID, claimed.LeaseEpoch)
			return
		}
		userPrompt = ""
		// 恢复消息不扣上轮引用；其内容留在 conversation，引用只属于当前轮原始消息。
		userSpans = nil
	}
	if latest, stateErr := s.mutateStateFenced(runCtx, fence, nil, func(st *runState) {
		st.SystemPromptSections = systemSpans
		st.UserPromptSections = userSpans
		if len(resumeWaitingBatch) > 0 {
			st.WaitingCallID = resumeWaitingBatch[0].ID
		}
	}); stateErr != nil {
		logger.Error("persist prompt source spans failed", "err", stateErr)
		s.releaseLease(runID, claimed.LeaseEpoch)
		return
	} else {
		state = latest
	}
	runtimeTools := make([]runtime.ToolSpec, 0, len(specs))
	for _, spec := range specs {
		runtimeTools = append(runtimeTools, runtime.ToolSpec{Name: spec.Name, Description: spec.Description, Parameters: spec.Parameters})
	}
	model := state.Model
	modelID := kernel.FirstNonEmpty(model.ModelKey, model.LogicalModelID, model.DisplayName, "canvas-bridge-model")
	proc, err := s.ports.Runtime.Processes.StartSession(runCtx, runtime.Request{
		ProtocolVersion: agentdto.BridgeProtocolVersion, RunID: runID,
		ConversationID: run.ConversationID, ProjectID: run.ProjectID,
		BridgeURL: bridgeSession.URL, BearerToken: bridgeSession.Token,
		Model: runtime.ModelConfig{
			Provider: "canvas-bridge", ID: modelID, Name: kernel.FirstNonEmpty(model.DisplayName, modelID),
			Reasoning: model.SupportsThinking, SupportsImages: model.SupportsImages, ContextWindow: model.ContextWindow, MaxTokens: model.MaxTokens,
			ThinkingLevels: model.ThinkingLevels,
		},
		ThinkingLevel: state.ThinkingLevel,
		SystemPrompt:  systemPrompt,
		Prompt:        userPrompt,
		SessionJSONL:  sessionJSONL,
		Tools:         runtimeTools,
		MaxSteps:      agentservice.EffectiveMaxSteps(run.MaxSteps, s.cfg.MaxStepsDefault),
		TimeoutMS:     s.cfg.RunTimeout.Milliseconds(),
		Resume:        resumeRequest,
	})
	if err != nil {
		if runCtx.Err() != nil {
			s.releaseLease(runID, claimed.LeaseEpoch)
			return
		}
		_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, "runtime_start_failed", err.Error())
		s.releaseLease(runID, claimed.LeaseEpoch)
		return
	}
	recordNodeStartMetric(s.metrics, "started", "")

	settled := false
	runtimeErrorCode, runtimeErrorMessage := "", ""
	historyFailed := false
	for line := range proc.Events() {
		switch line.Type {
		case "session_snapshot":
			if saveErr := s.saveSessionSnapshot(ctx, fence, line.SessionJSONL); saveErr != nil {
				if errors.Is(saveErr, ErrStaleLease) {
					cancelSession()
				} else if !historyFailed && (errors.Is(saveErr, repository.ErrPiSessionCapacityExceeded) || errors.Is(saveErr, errAgentHistoryPolicy)) {
					historyFailed = true
					code, message := "agent_history_capacity_exceeded", "Agent 历史容量已满或单次会话快照超出上限"
					if errors.Is(saveErr, errAgentHistoryPolicy) {
						code, message = "agent_history_policy_unavailable", "Agent 历史容量策略不可用"
					}
					_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, code, message)
					proc.Cancel()
				} else if !historyFailed {
					logger.Warn("save agent session snapshot failed", "err", saveErr)
				}
			}
		case "settled":
			settled = true
		case "runtime_error":
			runtimeErrorCode = kernel.FirstNonEmpty(line.Code, "runtime_error")
			runtimeErrorMessage = line.Message
		case "pi_event":
			if len(line.Event) > 0 {
				if evErr := s.HandleEvent(ctx, fence, agentdto.BridgeEventRequest{ProtocolVersion: agentdto.BridgeProtocolVersion, RunID: runID, Event: line.Event}); errors.Is(evErr, ErrStaleLease) {
					cancelSession()
				}
			}
		case "protocol_error", "log":
			logger.Warn("agent runtime diagnostic", "node_pid", proc.PID(), "line_type", line.Type, "message", line.Message)
		}
		if leaseLost.Load() {
			break
		}
	}
	if leaseLost.Load() {
		// 失租跳出事件消费循环后，异步排干残留事件流并主动取消子进程，
		// 避免输出缓冲满阻塞 proc.Wait() 触发 5 秒强杀卡顿。
		proc.Cancel()
		go func() {
			defer observability.RecoverGoroutine("agent_runtime_drain", nil)
			for range proc.Events() {
			}
		}()
	}
	waitErr := proc.Wait()
	closeBridge()
	recordNodeStartMetric(s.metrics, "exited", "")
	if leaseLost.Load() {
		s.releaseRunCaches(runID)
		s.recordRecovery("lease_lost")
		return
	}
	if runCtx.Err() != nil {
		if ctx.Err() != nil {
			// 服务优雅关停：不写业务终态，释放租约等待新实例恢复。
			s.releaseLease(runID, claimed.LeaseEpoch)
			return
		}
		// 单 Run 超时。
		_ = s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, "run_timeout", "Run 执行超时")
		s.recordRunMetric("failed")
		return
	}
	// 若期间被用户取消、会话已被删除或已通过等待态释放租约挂起（waiting_input/waiting_approval/waiting_media），
	// 进程退出后直接按正常挂起/终态返回，绝不再次调用 completeRun 触发 ErrStaleLease。
	checkCtx, checkCancel := context.WithTimeout(ctx, 5*time.Second)
	current, found, loadErr := s.store.GetRun(checkCtx, runID)
	checkCancel()
	if loadErr == nil && (!found || (current != nil && (agentservice.IsTerminalStatus(current.Status) ||
		(agentservice.IsWaitingStatus(current.Status) && strings.TrimSpace(current.LeaseOwner) == "")))) {
		return
	}
	if settled && runtimeErrorCode == "" && runtimeErrorMessage == "" {
		if err := s.completeRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch); err != nil {
			logger.Error("complete agent run failed", "err", err)
		} else {
			s.recordRunMetric("completed")
		}
		return
	}
	code := kernel.FirstNonEmpty(runtimeErrorCode, "runtime_error")
	message := kernel.FirstNonEmpty(runtimeErrorMessage, "Agent 运行时未正常结束")
	if waitErr != nil && runtimeErrorMessage == "" {
		message = waitErr.Error()
		code = kernel.FirstNonEmpty(runtimeErrorCode, "runtime_crashed")
	}
	if err := s.failRun(runID, claimed.LeaseOwner, claimed.LeaseEpoch, code, message); err != nil {
		logger.Error("fail agent run failed", "err", err)
	}
	s.recordRunMetric("failed")
}

func (s *Service) latestSessionForRun(ctx context.Context, run *agentdto.AgentRun) (string, error) {
	latest, found, err := s.store.LatestPiSessionByRun(ctx, run.ID)
	if err != nil {
		return "", err
	}
	if !found {
		latest, found, err = s.store.LatestPiSessionByConversation(ctx, run.UserID, run.ProjectID, run.ConversationID)
	}
	if err != nil || !found {
		return "", err
	}
	if latest == nil || latest.ConversationID != run.ConversationID || strings.TrimSpace(latest.SessionJSONL) == "" {
		return "", errors.New("会话标识不匹配或快照为空")
	}
	return latest.SessionJSONL, nil
}

func (s *Service) releaseLease(runID string, epoch int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := s.store.ReleaseRunLease(ctx, runID, s.cfg.InstanceID, epoch); err != nil {
		s.logger.Warn("release agent lease failed", "run_id", runID, "lease_owner", s.cfg.InstanceID, "lease_epoch", epoch, "err", err)
	}
}
