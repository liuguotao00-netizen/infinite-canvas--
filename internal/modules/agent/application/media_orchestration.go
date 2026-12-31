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
		Preview: func(revision int64, ops []map[string]any, _ map[string]any, _ tools.ToolSideEffects) error {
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

func getRunContext(ctx context.Context, store *repository.Store, runID string) (*agentmodel.AgentRunContext, error) {
	runCtx, found, err := store.GetRunContext(ctx, runID)
	if err != nil || !found {
		return nil, err
	}
	return runCtx, nil
}

// activateMediaBatch 在批次正式获批激活时先幂等落盘新建占位节点、入边与可选编组，再将批次推进至 canary 或 running。
func (s *Service) activateMediaBatch(ctx context.Context, batchID string) (*agentmodel.MediaBatch, error) {
	batch, found, err := s.store.GetMediaBatch(ctx, batchID)
	if err != nil {
		return nil, err
	}
	if !found || batch == nil {
		return nil, kernel.NotFound("批量媒体记录不存在")
	}
	// 相位单调守卫：仅允许从 approval 阶段激活；崩溃重放遇到已推进至 canary/canary_done/running/done 的批次立即幂等返回，
	// 严禁将已推进批次倒退回 running 或重复触发建节点物化。
	if batch.Phase != agentdto.MediaBatchPhaseApproval {
		return batch, nil
	}
	if s.mediaBatch != nil {
		canvasChanged, matErr := s.mediaBatch.MaterializeOnActivate(ctx, batch)
		if matErr != nil {
			return nil, matErr
		}
		if canvasChanged != nil && strings.TrimSpace(batch.RunID) != "" {
			_ = s.emitCanvasChangedEvent(ctx, batch.RunID, "", 0, *canvasChanged)
		}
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
	// 激活推进成功后登记不可撤销的媒体突变屏障，防止后续试图越过批量生成步骤撤销同 Run 更早期画布步骤。
	s.recordMediaMutationNotUndoable(ctx, agentdto.ActionIntent{
		UserID:         batch.UserID,
		ProjectID:      batch.ProjectID,
		ConversationID: batch.ConversationID,
		RunID:          batch.RunID,
		CallID:         batch.CallID,
		Tool:           "generate_media_batch",
	})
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
		// 多媒体等待屏障：若当前 Run 尚无活跃 waiting_call（或原指针已脱离 waiting 态），将 waiting_call_id 指向本调用；
		// 否则保留队首活跃 waiting_call_id 不被后序并列调用覆盖，并将新 taskID 去重记录到 ActiveTaskIDs。
		trimmedTaskID := strings.TrimSpace(taskID)
		appendActiveTaskID(freshState, trimmedTaskID)
		if !containsString(freshState.WaitingCallIDs, w.ID) {
			freshState.WaitingCallIDs = append(freshState.WaitingCallIDs, w.ID)
		}
		keepHead := false
		headTaskID := ""
		if curID := strings.TrimSpace(row.WaitingCallID); curID != "" && curID != w.ID {
			if curW, found, loadErr := tx.GetWaitingCallByID(ctx, curID); loadErr == nil && found && curW != nil &&
				curW.RunID == run.ID && curW.Status == agentdto.WaitingCallStatusWaiting {
				keepHead = true
				headTaskID = strings.TrimSpace(curW.TaskID)
			}
		}
		if !keepHead {
			freshState.WaitingCallID = w.ID
			updates["waiting_call_id"] = w.ID
			updates["active_task_id"] = trimmedTaskID
		} else {
			freshState.WaitingCallID = strings.TrimSpace(row.WaitingCallID)
			if headTaskID != "" {
				updates["active_task_id"] = headTaskID
			} else {
				updates["active_task_id"] = lastActiveTaskID(freshState)
			}
		}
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

func resetStaleRetryLoadingNode(ctx context.Context, canvas agentdto.CanvasPort, batch *agentmodel.MediaBatch, nodeID string, itemIndex int, nextClientTaskID string) {
	if canvas == nil || batch == nil || strings.TrimSpace(nodeID) == "" {
		return
	}
	snap, err := canvas.GetProject(ctx, batch.UserID, batch.ProjectID)
	if err != nil {
		return
	}
	prefix := fmt.Sprintf("batch:%s:%d:", batch.ID, itemIndex)
	for _, n := range snap.Nodes {
		if stringValue(n["id"]) != nodeID {
			continue
		}
		meta, _ := n["metadata"].(map[string]any)
		if meta == nil || stringValue(meta["status"]) != "loading" {
			return
		}
		curTaskKey := stringValue(meta["clientTaskId"])
		if !strings.HasPrefix(curTaskKey, prefix) || curTaskKey == nextClientTaskID {
			return
		}
		ops := []map[string]any{{
			"type": "patch_node",
			"id":   nodeID,
			"before": map[string]any{
				"metadata.status":       meta["status"],
				"metadata.clientTaskId": meta["clientTaskId"],
				"metadata.taskId":       meta["taskId"],
			},
			"patch": map[string]any{
				"metadata.status":       "idle",
				"metadata.clientTaskId": nil,
				"metadata.taskId":       nil,
			},
		}}
		_, _ = canvas.ApplyOperations(ctx, batch.UserID, batch.ProjectID, "mb-reset-"+nextClientTaskID, snap.Revision, ops)
		return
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
	var maxTasks, usedTasks, maxVideoSecs, usedVideoSecs int
	if strings.TrimSpace(old.Intent.RunID) != "" {
		if run, ok, runErr := s.store.GetRun(ctx, old.Intent.RunID); runErr == nil && ok && run != nil {
			maxCreditsMicro, _ = agentbudget.CreditsToMicrocredits(run.MaxCredits)
			maxTasks = run.MaxGenerationTasks
			maxVideoSecs = run.MaxVideoSeconds
			if st, parseErr := parseRunState(run.StateJSON); parseErr == nil && st != nil {
				usedTasks = st.GeneratedMediaTasks
				usedVideoSecs = st.GeneratedVideoSecs
			}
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
		MaxGenerationTasks:      maxTasks,
		UsedGenerationTasks:     usedTasks,
		MaxVideoSeconds:         maxVideoSecs,
		UsedVideoSeconds:        usedVideoSecs,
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

// emitMediaBatchProgress 将全量或增量 media_batch_progress 事件追加到 Run 事件流并广播。
func (s *Service) emitMediaBatchProgress(ctx context.Context, runID string, payload agentdto.MediaBatchProgressPayload) {
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return
	}
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		if lockErr := tx.LockRunForEvents(ctx, runID); lockErr != nil {
			return lockErr
		}
		return appendRunEventTx(ctx, tx, runID, agentdto.EventMediaBatchProgress, payload)
	})
	if err != nil {
		s.logger.Warn("append media_batch_progress failed", "run_id", runID, "batch_id", payload.BatchID, "err", err)
		return
	}
	s.broker.Publish(runID)
}

// wakeRunAfterMediaBatch 在 canary_done 或 done 时把批次汇总结果写入活跃等待调用，
// 并统一经 waiting.Engine.DecideRunWakeUpTx 执行 Multi-Wait 屏障判定后再唤醒未终态 Run。
func (s *Service) wakeRunAfterMediaBatch(ctx context.Context, batch *agentmodel.MediaBatch, reason string) {
	if batch == nil {
		return
	}
	// 外部 request_approval 批次完成后同步推进外部 WaitingCall 为 ready，避免残留至 30 分钟超时。
	if strings.TrimSpace(batch.RunID) == "" {
		if strings.TrimSpace(batch.ApprovalID) != "" {
			if w, wFound, err := s.store.GetActiveWaitingCallByBatch(ctx, batch.ID); err == nil && wFound && w != nil && w.Runtime != "api" {
				items, _ := mediabatch.DecodeItems(batch.ItemsJSON)
				rawResume, _ := json.Marshal(agentdto.WorkResumePayload{
					WaitingCallID: w.ID, CallID: w.CallID, Tool: w.ToolName, Kind: agentdto.WaitingCallKindMediaBatch,
					FormID: w.FormID, FormVersion: w.FormVersion,
					Approval: &agentdto.ApprovalResumePayload{
						ApprovalID: batch.ApprovalID, Tool: w.ToolName, Stage: "media", Decision: "approved",
						Executed: true, Outcome: agentdto.ToolOutcomeCompleted,
						Result: map[string]any{"ok": true, "batchId": batch.ID, "phase": batch.Phase, "reason": reason, "progress": mediabatch.BuildProgressPayload(batch, items)},
					},
				})
				_, _ = s.store.MarkWaitingCallReady(ctx, w.ID, w.FormID, w.FormVersion, string(rawResume), time.Now().UTC())
			}
		}
		return
	}
	run, found, err := s.store.GetRun(ctx, batch.RunID)
	if err != nil || !found || run == nil || agentservice.IsTerminalStatus(run.Status) {
		return
	}
	w, wFound, err := s.store.GetActiveWaitingCallByBatch(ctx, batch.ID)
	if err != nil {
		return
	}
	if !wFound || w == nil {
		w, wFound, err = s.store.GetWaitingCallByRunCall(ctx, batch.RunID, batch.CallID)
		if err != nil || !wFound || w == nil {
			return
		}
	}
	items, _ := mediabatch.DecodeItems(batch.ItemsJSON)
	summary := map[string]any{
		"ok":       true,
		"batchId":  batch.ID,
		"phase":    batch.Phase,
		"reason":   reason,
		"progress": mediabatch.BuildProgressPayload(batch, items),
	}
	resume := agentdto.WorkResumePayload{
		WaitingCallID: w.ID,
		CallID:        w.CallID,
		Tool:          w.ToolName,
		Kind:          agentdto.WaitingCallKindMediaBatch,
		FormID:        w.FormID,
		FormVersion:   w.FormVersion,
		Approval: &agentdto.ApprovalResumePayload{
			ApprovalID: batch.ApprovalID,
			Tool:       w.ToolName,
			Stage:      "media",
			Decision:   "approved",
			Executed:   true,
			Outcome:    agentdto.ToolOutcomeCompleted,
			Result:     summary,
		},
	}
	rawResume, _ := json.Marshal(resume)
	now := time.Now().UTC()
	var wake bool
	txErr := s.store.Transaction(ctx, func(tx *repository.Store) error {
		if err := tx.LockRunForEvents(ctx, run.ID); err != nil {
			return err
		}
		latest, ok, err := tx.GetRun(ctx, run.ID)
		if err != nil || !ok || latest == nil || agentservice.IsTerminalStatus(latest.Status) {
			return err
		}
		marked, err := tx.MarkWaitingCallReady(ctx, w.ID, w.FormID, w.FormVersion, string(rawResume), now)
		if err != nil || !marked {
			return err
		}
		emit := func(kind string, payload any) error {
			return appendRunEventAtTx(ctx, tx, latest.ID, kind, payload, now)
		}
		if _, err := s.finalizeWaitingToolCallTx(ctx, tx, latest.ID, w, string(rawResume), latest.LeaseEpoch, emit, now); err != nil {
			return err
		}
		decision, decErr := s.waitingEng.DecideRunWakeUpTx(ctx, waitingStoreAdapter{Store: tx}, latest.ID, latest.Status, w.ID)
		if decErr != nil {
			return decErr
		}
		updates := map[string]any{
			"waiting_call_id": decision.NextWaitingID,
			"active_task_id":  decision.NextActiveTask,
			"revision":        latest.Revision + 1,
			"updated_at":      now,
		}
		if freshState, parseErr := parseRunState(latest.StateJSON); parseErr == nil && freshState != nil {
			freshState.WaitingCallID = decision.NextWaitingID
			if decision.ClearActiveList {
				freshState.ActiveTaskIDs = nil
			}
			updates["state_json"] = encodeRunState(freshState)
		}
		if decision.ShouldWake {
			if err := emit(agentdto.EventRunStatus, agentdto.RunStatusPayload{
				Status:   agentdto.RunStatusQueued,
				Revision: latest.Revision + 1,
			}); err != nil {
				return err
			}
			updates["status"] = agentdto.RunStatusQueued
			updates["lease_owner"] = ""
			updates["lease_expires_at"] = nil
			wake = true
		} else if decision.NextRunStatus != "" && decision.NextRunStatus != latest.Status {
			updates["status"] = decision.NextRunStatus
		}
		updated, casErr := tx.UpdateRunCAS(ctx, latest.ID, latest.Revision, updates)
		if casErr != nil {
			return casErr
		}
		if !updated {
			return ErrStaleLease
		}
		return nil
	})
	if txErr != nil {
		s.logger.Warn("wake run after media batch failed", "run_id", run.ID, "batch_id", batch.ID, "err", txErr)
		return
	}
	if wake {
		s.broker.Publish(run.ID)
		s.scheduleResumeRun(run.ID)
	}
}
