package application

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"mfncanvas/internal/modules/agent/application/mediabatch"
	"mfncanvas/internal/modules/agent/application/payment"
	"mfncanvas/internal/modules/agent/application/tools"
	"mfncanvas/internal/modules/agent/application/waiting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/agentbudget"
)

//go:embed prompts/skills/*.md
var builtinSkillsFS embed.FS

// servicePaymentExecutor 将组合根的 tools.Registry 适配为 payment.ToolExecutor 窄接口。
type servicePaymentExecutor struct {
	svc *Service
}

func (e servicePaymentExecutor) PreviewMedia(ctx context.Context, input payment.MediaPreviewInput) (payment.MediaPreviewOutput, error) {
	var out payment.MediaPreviewOutput
	ec := &tools.ExecContext{
		Ctx:                ctx,
		UserID:             input.Parent.UserID,
		ProjectID:          input.Parent.ProjectID,
		RunID:              input.Parent.RunID,
		CallID:             input.Parent.CallID,
		Selection:          input.Selection,
		AgentTurnID:        input.TurnID,
		MaxCredits:         input.MaxCredits,
		MaxGenerationTasks: input.MaxGenerationTasks,
		MaxVideoSeconds:    input.MaxVideoSeconds,
		MediaBudget: &agentservice.MediaBudget{
			MaxTasks:        input.MaxGenerationTasks,
			MaxVideoSeconds: input.MaxVideoSeconds,
			UsedTasks:       input.UsedTasks,
			UsedVideoSecs:   input.UsedVideoSecs,
		},
		PreparePayment: func(req agentdto.MediaTaskRequest) error {
			out.Request = req
			return nil
		},
		Preview: func(revision int64, ops []map[string]any, _ map[string]any) error {
			out.Revision = revision
			out.Operations = ops
			return nil
		},
	}
	res, _, err := e.svc.registry.Execute(ec, input.Tool, input.Args)
	out.Result = res
	return out, err
}

func (e servicePaymentExecutor) SubmitApproved(ctx context.Context, intent agentdto.ActionIntent, req agentdto.MediaTaskRequest) (map[string]any, error) {
	ec := &tools.ExecContext{
		Ctx:       ctx,
		UserID:    intent.UserID,
		ProjectID: intent.ProjectID,
		RunID:     intent.RunID,
		CallID:    intent.CallID,
	}
	res, _, err := e.svc.registry.SubmitApproved(ec, intent.Tool, req)
	return res, err
}

// ReviseAction 委托 payment.Service 执行媒体重报价（自动采用最新画布版本并支持批量重报价）。
func (s *Service) ReviseAction(ctx context.Context, userID string, req agentdto.ActionEditRequest) (agentdto.ActionCard, error) {
	return s.paymentSvc.Revise(ctx, userID, req)
}

func (s *Service) getRunContext(ctx context.Context, runID string) (*agentmodel.AgentRunContext, error) {
	runCtx, found, err := s.store.GetRunContext(ctx, runID)
	if err != nil || !found {
		return nil, err
	}
	return runCtx, nil
}

// activateMediaBatch 将 approval 阶段的批次推进至 canary 或 running 并返回最新记录。
func (s *Service) activateMediaBatch(ctx context.Context, batchID string) (*agentmodel.MediaBatch, error) {
	batch, found, err := s.store.GetMediaBatch(ctx, batchID)
	if err != nil {
		return nil, err
	}
	if !found || batch == nil {
		return nil, kernel.NotFound("批量媒体记录不存在")
	}
	nextPhase := agentdto.MediaBatchPhaseRunning
	if batch.Canary {
		nextPhase = agentdto.MediaBatchPhaseCanary
	}
	ok, err := s.store.UpdateMediaBatchCAS(ctx, batch.ID, batch.Revision, map[string]any{
		"phase":      nextPhase,
		"updated_at": time.Now().UTC(),
	})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, kernel.Conflict("批次状态已变化，请重试")
	}
	batch.Phase = nextPhase
	batch.Revision++
	return batch, nil
}

// observeRunningMediaCard 观察单笔已提交的异步媒体任务（供 MediaWaiterPool 与 Recovery 复用）：
//   - 任务仍在运行：返回 done=false 继续等待；
//   - 遇到 404/命令损坏等不可恢复永久错误：包装 waiting.ErrPermanentObserveError，由观察池立即收敛 Attempt 为 failed 并退出协程；
//   - 任务已达终态：调用 ReconcileMedia 回写画布、收敛 Attempt 状态；
//   - 若 Run 仍处于 waiting_media：注入真实成品/失败回执唤醒原 Pi 会话续跑；
//   - 若 Run 已被用户取消或已终态：仅完成画布回写与 Attempt 收敛，绝不唤醒 Pi。
func (s *Service) observeRunningMediaCard(ctx context.Context, card agentdto.ActionCard, taskID string) (bool, error) {
	var cmd payment.Command
	if err := json.Unmarshal([]byte(card.Intent.Command), &cmd); err != nil {
		return false, fmt.Errorf("%w: 媒体命令快照损坏: %v", waiting.ErrPermanentObserveError, err)
	}
	nodeID := strings.TrimSpace(cmd.Request.NodeID)
	attemptKey := kernel.FirstNonEmpty(strings.TrimSpace(cmd.Request.ClientTaskID), strings.TrimSpace(card.Intent.ActionKey))
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		taskID = extractRunningTaskID(card)
	}
	ec := &tools.ExecContext{
		Ctx:       ctx,
		UserID:    card.Intent.UserID,
		ProjectID: card.Intent.ProjectID,
		RunID:     card.Intent.RunID,
		// 使用独立 observe 前缀 + taskID，避免与建单阶段 writeMediaNodeState 撞画布 mutationID 幂等收据而被静默跳过。
		CallID: "observe:" + card.Intent.CallID + ":" + taskID,
	}
	res, _, err := s.registry.ReconcileMedia(ec, nodeID, attemptKey, taskID)
	if err != nil {
		var appErr *kernel.AppError
		if errors.As(err, &appErr) && appErr.Status == 404 {
			return false, fmt.Errorf("%w: %v", waiting.ErrPermanentObserveError, err)
		}
		return false, err
	}
	if inProgress, _ := res["inProgress"].(bool); inProgress {
		return false, nil
	}
	nextState := payment.AttemptStateForResult(res)
	if nextState == agentdto.AttemptStateRunning {
		return false, nil
	}
	raw, _ := json.Marshal(res)
	_ = s.store.FinishAction(ctx, card.Attempt.ID, nextState, string(raw))
	_, _ = s.conversationWork(ctx, card.Intent.UserID, agentdto.WorkRequest{Project: card.Intent.ProjectID, Conversation: card.Intent.ConversationID}, "read", nil)
	if card.Intent.Runtime == "api" && strings.TrimSpace(card.Intent.RunID) != "" {
		run, found, getErr := s.store.GetRun(ctx, card.Intent.RunID)
		if getErr == nil && found && run != nil && !agentservice.IsTerminalStatus(run.Status) {
			executed := nextState == agentdto.AttemptStateCompleted
			outcome := agentdto.ToolOutcomeCompleted
			if !executed {
				outcome = agentdto.ToolStatusFailed
			}
			s.finishApprovalWaiting(ctx, &card, "approved", executed, outcome, res)
		}
	}
	return true, nil
}

// failObservedMediaCard 在 MediaWaiterPool 遇到永久错误或连续观察失败达上限时收敛 Attempt 为 failed 并释放等待态。
func failObservedMediaCard(ctx context.Context, s *Service, card agentdto.ActionCard, taskID string, observeErr error) {
	if s == nil || strings.TrimSpace(card.Attempt.ID) == "" {
		return
	}
	msg := "媒体任务观察失败"
	if observeErr != nil && strings.TrimSpace(observeErr.Error()) != "" {
		msg = observeErr.Error()
	}
	res := map[string]any{
		"ok":      false,
		"code":    "media_observe_failed",
		"taskId":  strings.TrimSpace(taskID),
		"message": msg,
	}
	raw, _ := json.Marshal(res)
	_ = s.store.FinishAction(ctx, card.Attempt.ID, agentdto.AttemptStateFailed, string(raw))
	if card.Intent.Runtime == "api" && strings.TrimSpace(card.Intent.RunID) != "" {
		run, found, getErr := s.store.GetRun(ctx, card.Intent.RunID)
		if getErr == nil && found && run != nil && !agentservice.IsTerminalStatus(run.Status) {
			s.finishApprovalWaiting(ctx, &card, "approved", false, agentdto.ToolStatusFailed, res)
		}
	}
}

// registerAutoMediaWait 在 auto 模式异步建单进入 running 后，通过 waiting.Engine 单源登记 waiting_call(kind="media")、
// 绑定 Run 等待指针并挂载零轮询 MediaWaiterPool。
func (s *Service) registerAutoMediaWait(
	ctx context.Context,
	fence agentdto.RunLeaseFence,
	run *agentdto.AgentRun,
	callID, toolName string,
	card agentdto.ActionCard,
	taskID, nodeID string,
) (*agentmodel.WaitingCall, error) {
	now := time.Now().UTC()
	expiresAt := now.Add(60 * time.Minute)
	var registered *agentmodel.WaitingCall
	_, err := s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, row *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		freshState, parseErr := parseRunState(row.StateJSON)
		if parseErr != nil {
			return nil, parseErr
		}
		w, waitErr := s.waitingEng.RegisterMediaWaitTx(ctx, waitingStoreAdapter{Store: tx}, waiting.RegisterMediaWaitInput{
			UserID:         run.UserID,
			ProjectID:      run.ProjectID,
			ConversationID: run.ConversationID,
			Runtime:        "api",
			Kind:           agentdto.WaitingCallKindMedia,
			RunID:          run.ID,
			CallID:         callID,
			ToolName:       toolName,
			FormID:         card.Approval.ID,
			FormVersion:    card.Intent.Version,
			TaskID:         strings.TrimSpace(taskID),
			ArgumentsJSON:  card.Intent.Command,
			ExpiresAt:      expiresAt,
			Now:            now,
		})
		if waitErr != nil {
			return nil, waitErr
		}
		registered = w
		pending := pendingToolResult(agentdto.ToolPendingWaitingMedia, "媒体任务已提交，正在等待生成完成", map[string]any{
			"approvalId":    card.Approval.ID,
			"waitingCallId": w.ID,
			"taskId":        strings.TrimSpace(taskID),
			"nodeId":        strings.TrimSpace(nodeID),
			"kind":          agentdto.WaitingCallKindMedia,
		})
		updates, settleErr := s.settlePreviousResumeTx(ctx, tx, row, freshState, emit, now)
		if settleErr != nil {
			return nil, settleErr
		}
		if _, err := tx.UpdateToolCallPending(ctx, run.ID, callID, w.ID, agentservice.EncodeToolResult(pending), fence.LeaseEpoch); err != nil {
			return nil, err
		}
		if err := emit(agentdto.EventToolPending, agentdto.ToolPendingPayload{
			CallID: callID, Name: toolName, Code: agentdto.ToolPendingWaitingMedia,
			Summary: "媒体任务已提交，正在等待生成完成", WaitingCallID: w.ID, ApprovalID: card.Approval.ID,
			IntentID: card.Intent.ID, TaskID: strings.TrimSpace(taskID), Kind: agentdto.WaitingCallKindMedia,
		}); err != nil {
			return nil, err
		}
		if err := emit(agentdto.EventWaitingCall, waitingCallEventPayload(w)); err != nil {
			return nil, err
		}
		// 保持与 registerWaitingInTx 一致：先保留租约让 Pi 刷新末行快照并正常退出，由 completeRun 原子 park 至 waiting_media 并释放租约。
		freshState.WaitingCallID = w.ID
		updates["waiting_call_id"] = w.ID
		updates["active_task_id"] = strings.TrimSpace(taskID)
		updates["state_json"] = encodeRunState(freshState)
		return updates, nil
	})
	if err != nil {
		return nil, err
	}
	if s.mediaWaiters != nil {
		s.mediaWaiters.Watch(card, taskID)
	}
	return registered, nil
}

// promoteApprovalToMediaWait 在人工审批批准并异步提交媒体后，通过 waiting.Engine 单源将 waiting_call
// 从 approval 原位晋升为 media/media_batch 并置 Run 为 waiting_media（严格校验 UpdateRunCAS ok）。
func (s *Service) promoteApprovalToMediaWait(
	ctx context.Context,
	card agentdto.ActionCard,
	kind, taskID, batchID string,
	ttl time.Duration,
) error {
	if card.Intent.Runtime != "api" || strings.TrimSpace(card.Intent.RunID) == "" {
		return nil
	}
	if ttl <= 0 {
		ttl = 60 * time.Minute
	}
	now := time.Now().UTC()
	var promoted *agentmodel.WaitingCall
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		if err := tx.LockRunForEvents(ctx, card.Intent.RunID); err != nil {
			return err
		}
		run, found, err := tx.GetRun(ctx, card.Intent.RunID)
		if err != nil || !found || run == nil || agentservice.IsTerminalStatus(run.Status) {
			return err
		}
		w, ok, err := s.waitingEng.PromoteApprovalToMediaWaitTx(ctx, waitingStoreAdapter{Store: tx}, card.Approval.ID, kind, taskID, batchID, now.Add(ttl), now)
		if err != nil || !ok || w == nil {
			return err
		}
		promoted = w
		emit := func(eventKind string, payload any) error {
			return appendRunEventAtTx(ctx, tx, run.ID, eventKind, payload, now)
		}
		// 同步把已持久化的工具调用快照从 waiting_approval 原位推进到 waiting_media 并补发 tool_pending，
		// 保证实时 SSE 流、历史事件回放与刷新页面快照投影三者完全一致，避免前端工具行与顶部状态卡在「等待审批」。
		callID := kernel.FirstNonEmpty(strings.TrimSpace(w.CallID), strings.TrimSpace(card.Intent.CallID))
		toolName := kernel.FirstNonEmpty(strings.TrimSpace(w.ToolName), strings.TrimSpace(card.Intent.Tool))
		trimmedTaskID := strings.TrimSpace(taskID)
		trimmedBatchID := strings.TrimSpace(batchID)
		summary := "媒体任务已提交，正在等待生成完成"
		pendingExtra := map[string]any{
			"approvalId":    card.Approval.ID,
			"intentId":      card.Intent.ID,
			"waitingCallId": w.ID,
			"kind":          kind,
		}
		if kind == agentdto.WaitingCallKindMediaBatch {
			summary = "批量媒体任务已批准，正在后台并发生成"
			if trimmedBatchID != "" {
				pendingExtra["batchId"] = trimmedBatchID
			}
		} else {
			if trimmedTaskID != "" {
				pendingExtra["taskId"] = trimmedTaskID
			}
			var payCmd payment.Command
			if json.Unmarshal([]byte(card.Intent.Command), &payCmd) == nil && strings.TrimSpace(payCmd.Request.NodeID) != "" {
				pendingExtra["nodeId"] = strings.TrimSpace(payCmd.Request.NodeID)
			}
		}
		if callID != "" {
			pending := pendingToolResult(agentdto.ToolPendingWaitingMedia, summary, pendingExtra)
			if _, err := tx.UpdateToolCallPending(ctx, run.ID, callID, w.ID, agentservice.EncodeToolResult(pending), run.LeaseEpoch); err != nil {
				return err
			}
			if err := emit(agentdto.EventToolPending, agentdto.ToolPendingPayload{
				CallID:        callID,
				Name:          toolName,
				Code:          agentdto.ToolPendingWaitingMedia,
				Summary:       summary,
				WaitingCallID: w.ID,
				ApprovalID:    card.Approval.ID,
				IntentID:      card.Intent.ID,
				TaskID:        trimmedTaskID,
				BatchID:       trimmedBatchID,
				Kind:          kind,
			}); err != nil {
				return err
			}
		}
		if err := emit(agentdto.EventWaitingCall, waitingCallEventPayload(w)); err != nil {
			return err
		}
		if err := emit(agentdto.EventRunStatus, agentdto.RunStatusPayload{
			Status: agentdto.RunStatusWaitingMedia, Revision: run.Revision + 1,
		}); err != nil {
			return err
		}
		updated, err := tx.UpdateRunCAS(ctx, run.ID, run.Revision, map[string]any{
			"status":         agentdto.RunStatusWaitingMedia,
			"active_task_id": trimmedTaskID,
			"revision":       run.Revision + 1,
			"updated_at":     now,
		})
		if err != nil {
			return err
		}
		if !updated {
			return ErrStaleLease
		}
		return nil
	})
	if err != nil {
		return err
	}
	if promoted != nil {
		s.broker.Publish(card.Intent.RunID)
		if kind == agentdto.WaitingCallKindMedia && s.mediaWaiters != nil {
			s.mediaWaiters.Watch(card, taskID)
		}
	}
	return nil
}

// reconcileSubmittingBatchItem 在崩溃重启恢复遇到 submitting 过渡态条目时，先按已落盘的 ClientTaskID 幂等查单对账。
func reconcileSubmittingBatchItem(ctx context.Context, s *Service, batch *agentmodel.MediaBatch, item *mediabatch.BatchItem) (string, string, string, bool, bool, error) {
	if s == nil || s.ports.Media.Media == nil {
		return "", "", "", false, false, errors.New("媒体服务未配置")
	}
	clientTaskID := strings.TrimSpace(item.ClientTaskID)
	if clientTaskID == "" {
		return "", "", "提交中断且缺少幂等键，未生成任务", false, false, nil
	}
	taskID, err := s.ports.Media.Media.AgentMediaTaskID(ctx, batch.UserID, batch.ProjectID, item.NodeID, clientTaskID)
	if err != nil {
		return "", "", "", false, false, err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return "", "", "提交中断，上游未创建任务，可重试", false, false, nil
	}
	probe := *item
	probe.TaskID = taskID
	status, errMsg, done, obsErr := s.observeMediaBatchItem(ctx, batch, &probe)
	if obsErr != nil {
		// 已确认上游任务存在，至少先恢复为 submitted + taskID，避免重复建单。
		return taskID, "", "", false, true, nil
	}
	return taskID, status, errMsg, done, true, nil
}

// finishMediaBatchApproval 在批次进入 phase="done" 时同步收敛关联审批卡的 ActionAttempt，
// 彻底解除会话与画布删除时的 409 ErrPaymentUnresolved 死锁。
func finishMediaBatchApproval(ctx context.Context, s *Service, batch *agentmodel.MediaBatch, items []mediabatch.BatchItem) {
	if s == nil || batch == nil || strings.TrimSpace(batch.ApprovalID) == "" {
		return
	}
	cards, err := s.store.ActionCards(ctx, batch.UserID, batch.ProjectID, batch.ConversationID, batch.ApprovalID)
	if err != nil || len(cards) != 1 {
		return
	}
	card := cards[0]
	if card.Attempt.State == agentdto.AttemptStateCompleted || card.Attempt.State == agentdto.AttemptStateFailed || card.Attempt.State == agentdto.AttemptStateClosed {
		return
	}
	var succeeded, failed, cancelled int
	for _, it := range items {
		switch it.Status {
		case agentdto.MediaBatchItemSucceeded:
			succeeded++
		case agentdto.MediaBatchItemFailed:
			failed++
		case agentdto.MediaBatchItemCancelled:
			cancelled++
		}
	}
	targetState := agentdto.AttemptStateCompleted
	if failed > 0 && succeeded == 0 {
		targetState = agentdto.AttemptStateFailed
	}
	receipt, _ := json.Marshal(map[string]any{
		"batchId":   batch.ID,
		"phase":     batch.Phase,
		"total":     len(items),
		"succeeded": succeeded,
		"failed":    failed,
		"cancelled": cancelled,
	})
	if card.Attempt.State == agentdto.AttemptStateReady {
		_, _ = s.store.ClaimAction(ctx, card, time.Now().UTC())
	}
	if err := s.store.FinishAction(ctx, card.Attempt.ID, targetState, string(receipt)); err != nil {
		s.logger.Warn("finish media batch approval attempt failed", "batch_id", batch.ID, "approval_id", batch.ApprovalID, "err", err)
	}
}

// buildMediaBatchCommandJSON 锁死批量审批卡前后端 Command 契约：
// 严格分离 displayModelName（展示名）与 selection（真实 logicalModelId/channelId/modelKey），绝不输出混淆的 model 字段。
func buildMediaBatchCommandJSON(
	batch *agentmodel.MediaBatch,
	items []mediabatch.BatchItem,
	selection agentdto.ModelSelection,
	args map[string]any,
	capMicro int64,
	summary string,
) string {
	itemViews := make([]map[string]any, 0, len(items))
	for _, it := range items {
		itemViews = append(itemViews, map[string]any{
			"index":  it.Index,
			"nodeId": it.NodeID,
			"title":  it.Title,
		})
	}
	selMap := map[string]any{}
	if id := strings.TrimSpace(selection.LogicalModelID); id != "" {
		selMap["logicalModelId"] = id
	}
	if ch := strings.TrimSpace(selection.ChannelID); ch != "" {
		selMap["channelId"] = ch
	}
	if mk := strings.TrimSpace(selection.ModelKey); mk != "" {
		selMap["modelKey"] = mk
	}
	cleanArgs := mediabatch.CleanMediaOptions(args)
	payload := map[string]any{
		"batchId":          batch.ID,
		"mode":             batch.Mode,
		"totalItems":       batch.TotalItems,
		"concurrency":      batch.Concurrency,
		"canary":           batch.Canary,
		"capMicrocredits":  capMicro,
		"summary":          summary,
		"displayModelName": batch.ModelName,
		"selection":        selMap,
		"args":             cleanArgs,
		"items":            itemViews,
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

// reviseMediaBatchAction 处理 generate_media_batch 批量审批卡的调参重报价：
// 生成全新 Intent.ID / Approval.ID / Attempt.ID 并递增 Version，同步刷新 batch.approval_id 与重算后的 Command/Digest。
func (s *Service) reviseMediaBatchAction(
	ctx context.Context,
	old agentdto.ActionCard,
	parent agentdto.ActionIntent,
	req agentdto.ActionEditRequest,
	project agentdto.CanvasProjectSnapshot,
) (agentdto.ActionCard, error) {
	if s.mediaBatch == nil {
		return agentdto.ActionCard{}, kernel.NewAppError(503, "批量媒体服务未就绪")
	}
	batch, found, err := s.store.GetMediaBatchByApproval(ctx, old.Approval.ID)
	if err != nil {
		return agentdto.ActionCard{}, err
	}
	if !found || batch == nil {
		return agentdto.ActionCard{}, kernel.NotFound("未找到对应的批量生成记录")
	}
	var maxCreditsMicro int64
	var usedCreditsMicro int64
	if strings.TrimSpace(old.Intent.RunID) != "" {
		if run, ok, runErr := s.store.GetRun(ctx, old.Intent.RunID); runErr == nil && ok && run != nil {
			maxCreditsMicro, _ = agentbudget.CreditsToMicrocredits(run.MaxCredits)
			if usage, verified := s.paymentSvc.VerifiedTurnUsage(ctx, old.Intent.UserID, run.AgentTurnID); verified {
				usedCreditsMicro = usage.HeldCreditsMicrocredits
			}
		}
	}
	nextApprovalID := "apv-" + uuid.NewString()
	revisedBatch, items, err := s.mediaBatch.ReviseBatch(ctx, mediabatch.ReviseBatchInput{
		BatchID:                 batch.ID,
		ApprovalID:              old.Approval.ID,
		NextApprovalID:          nextApprovalID,
		UserID:                  old.Intent.UserID,
		ProjectID:               old.Intent.ProjectID,
		Selection:               req.Selection,
		Patch:                   req.Args,
		MaxCreditsMicrocredits:  maxCreditsMicro,
		UsedCreditsMicrocredits: usedCreditsMicro,
	})
	if err != nil {
		return agentdto.ActionCard{}, err
	}
	var effectiveSelection agentdto.ModelSelection
	var effectiveArgs map[string]any
	if len(items) > 0 {
		effectiveSelection = items[0].Selection
		effectiveArgs = items[0].Options
	}
	summary := fmt.Sprintf("批量生成 %d 项 %s（并发 %d，总额封顶 %.4f 积分）", revisedBatch.TotalItems, revisedBatch.Mode, revisedBatch.Concurrency, float64(revisedBatch.CapMicrocredits)/1_000_000)
	cmdJSON := buildMediaBatchCommandJSON(revisedBatch, items, effectiveSelection, effectiveArgs, revisedBatch.CapMicrocredits, summary)

	nextIntent := parent
	if nextIntent.Version <= old.Intent.Version {
		nextIntent.Version = old.Intent.Version + 1
	}
	if project.Revision > 0 {
		nextIntent.Revision = project.Revision
	}
	if nextIntent.Revision < 1 {
		nextIntent.Revision = 1
	}
	nextIntent.Stage = "media"
	nextIntent.Tool = "generate_media_batch"
	nextIntent.Command = cmdJSON
	now := time.Now().UTC()
	nextCard, err := agentservice.FreezeAction(nextIntent, now)
	if err != nil {
		return agentdto.ActionCard{}, err
	}
	nextCard.Approval.ID = nextApprovalID
	nextCard.Approval.ExpiresAt = now.Add(30 * time.Minute)
	nextCard.Attempt.UpdatedAt = now
	return nextCard, nil
}
