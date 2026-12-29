package application

import (
	"context"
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

// submitMediaBatchItem 供 mediabatch.Runner 提交单条媒体任务：
// 使用 Runner 已 CAS 落盘的 item.ClientTaskID，完整走 CreateQuotedTask 准入与占位节点占用，
// 按三金额口径复核 price.ChargeLimit <= item.ChargeLimitMicrocredits（兼容视频 Token 10% 缓冲）。
func (s *Service) submitMediaBatchItem(ctx context.Context, batch *agentmodel.MediaBatch, item *mediabatch.BatchItem) (string, error) {
	if s.ports.Media.Media == nil {
		return "", errors.New("媒体服务未配置")
	}
	if s.ports.Workspace.Canvas == nil {
		return "", errors.New("画布服务未配置")
	}
	cleanOpts := mediabatch.CleanMediaOptions(item.Options)
	if item.SpecHash != "" {
		currentSpec := mediabatch.ComputeSpecHash(item.NodeID, batch.Mode, item.Prompt, item.DurationSeconds, cleanOpts, item.SourceNodeIDs)
		if currentSpec != item.SpecHash {
			return "", errors.New("批量条目规格已变化，未提交")
		}
	}
	sourceIDs := item.SourceNodeIDs
	if sourceIDs == nil {
		sourceIDs = []string{}
	}
	args := map[string]any{
		"nodeId":        item.NodeID,
		"prompt":        item.Prompt,
		"sourceNodeIds": sourceIDs,
	}
	for k, v := range cleanOpts {
		args[k] = v
	}
	if batch.Mode == "video" && item.DurationSeconds > 0 {
		args["seconds"] = item.DurationSeconds
	}
	if logicalID := strings.TrimSpace(item.Selection.LogicalModelID); logicalID != "" {
		args["logicalModelId"] = logicalID
	} else if ch, mk := strings.TrimSpace(item.Selection.ChannelID), strings.TrimSpace(item.Selection.ModelKey); ch != "" && mk != "" {
		args["channelId"] = ch
		args["modelKey"] = mk
	}
	toolName := map[string]string{
		"image": "generate_image",
		"video": "generate_video",
		"audio": "generate_audio",
	}[batch.Mode]
	if toolName == "" {
		return "", errors.New("无效的批量模式")
	}
	preview, err := (servicePaymentExecutor{svc: s}).PreviewMedia(ctx, payment.MediaPreviewInput{
		Parent: agentdto.ActionIntent{
			UserID:    batch.UserID,
			ProjectID: batch.ProjectID,
			RunID:     batch.RunID,
			CallID:    fmt.Sprintf("%s:item:%d:%d", batch.CallID, item.Index, item.Attempts),
		},
		Tool:      toolName,
		Selection: item.Selection,
		Args:      args,
	})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(preview.Request.Mode) == "" && strings.TrimSpace(preview.Request.Prompt) == "" {
		msg := stringValue(preview.Result["message"])
		if msg == "" {
			msg = "提交前预检未通过"
		}
		return "", errors.New(msg)
	}
	req := preview.Request
	// 严格使用 Runner 预先 CAS 落盘的稳定 ClientTaskID，并同步对齐画布占位操作里的 metadata.clientTaskId，
	// 保证画布节点、生成任务与批次条目三处 ClientTaskID 唯一一致，确保 ReconcileMedia 与崩溃恢复对账命中。
	clientTaskID := strings.TrimSpace(item.ClientTaskID)
	if clientTaskID == "" {
		clientTaskID = fmt.Sprintf("batch:%s:%d:%d", batch.ID, item.Index, item.Attempts)
		item.ClientTaskID = clientTaskID
	}
	req.IdempotencyKey = clientTaskID
	req.ClientTaskID = clientTaskID
	for _, op := range preview.Operations {
		if op["type"] != "patch_node" {
			continue
		}
		if patch, ok := op["patch"].(map[string]any); ok {
			if _, hasKey := patch["metadata.clientTaskId"]; hasKey {
				patch["metadata.clientTaskId"] = clientTaskID
			}
		}
	}
	price, err := s.ports.Media.Media.QuoteMedia(ctx, req)
	if err != nil {
		return "", err
	}
	price = price.Normalize()
	if item.ResolvedHash != "" && mediabatch.ComputeResolvedHash(price) != item.ResolvedHash {
		return "", errors.New("模型或价档解析结果已变化，未提交")
	}
	chargeCap := item.ChargeLimitMicrocredits
	if chargeCap <= 0 {
		chargeCap = item.AmountMicrocredits
	}
	if !price.IsFree() && chargeCap > 0 && price.ChargeLimit > chargeCap {
		return "", errors.New("实时报价高于批准单价上限，未提交")
	}
	if err := s.verifyBatchItemTurnBudget(ctx, batch, item, price); err != nil {
		return "", err
	}
	// 严格在数据库事务外读取画布并校验操作前置条件，严禁在 req.Consume 事务内嵌套调用 Canvas.GetProject。
	var baseRevision int64
	if len(preview.Operations) > 0 {
		snap, getErr := s.ports.Workspace.Canvas.GetProject(ctx, batch.UserID, batch.ProjectID)
		if getErr != nil {
			return "", getErr
		}
		if valErr := agentservice.ValidateCanvasOperations(preview.Operations, snap.Nodes, snap.Connections); valErr != nil {
			return "", valErr
		}
		baseRevision = snap.Revision
	}
	req.Price = &price
	var createdTaskID string
	req.Consume = func(unit any) error {
		if canvasUnit, ok := s.ports.Workspace.Canvas.(agentdto.CanvasUnitPort); ok && len(preview.Operations) > 0 {
			return canvasUnit.ApplyInUnit(ctx, unit, batch.UserID, batch.ProjectID, "batch-mut-"+uuid.NewString(), baseRevision, preview.Operations)
		}
		return nil
	}
	req.AfterCommit = func() {
		if canvasUnit, ok := s.ports.Workspace.Canvas.(agentdto.CanvasUnitPort); ok {
			canvasUnit.NotifyCommitted(ctx, batch.UserID, batch.ProjectID)
		}
	}
	res, err := s.ports.Media.Media.CreateAndWaitTask(ctx, req, func(id string) {
		createdTaskID = strings.TrimSpace(id)
	})
	if err != nil {
		return "", err
	}
	taskID := kernel.FirstNonEmpty(createdTaskID, strings.TrimSpace(res.TaskID))
	if taskID == "" {
		return "", errors.New(kernel.FirstNonEmpty(res.Error, "未返回任务 ID"))
	}
	if incErr := (paymentStoreAdapter{Store: s.store}).IncrementRunMediaCountTx(ctx, batch.RunID, 1, item.DurationSeconds); incErr != nil {
		s.logger.Warn("increment run media count after batch item submit failed", "run_id", batch.RunID, "batch_id", batch.ID, "err", incErr)
	}
	return taskID, nil
}

// verifyBatchItemTurnBudget 在批量单条提交前复核 Run 存活态与轮次预算（积分、任务数、视频秒数）。
func (s *Service) verifyBatchItemTurnBudget(ctx context.Context, batch *agentmodel.MediaBatch, item *mediabatch.BatchItem, price agentdto.MediaPrice) error {
	if batch == nil || strings.TrimSpace(batch.RunID) == "" {
		return nil
	}
	run, found, err := s.store.GetRun(ctx, batch.RunID)
	if err != nil {
		return err
	}
	if !found || run == nil || agentservice.IsTerminalStatus(run.Status) {
		return errors.New("所属 Run 已结束，停止提交新条目")
	}
	state, parseErr := parseRunState(run.StateJSON)
	if parseErr == nil && state != nil {
		if run.MaxGenerationTasks > 0 && state.GeneratedMediaTasks >= run.MaxGenerationTasks {
			return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮生成任务数量上限已用尽")
		}
		if run.MaxVideoSeconds > 0 && item.DurationSeconds > 0 && state.GeneratedVideoSecs+item.DurationSeconds > run.MaxVideoSeconds {
			return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮视频生成总秒数超出上限")
		}
	}
	if !price.IsFree() && run.MaxCredits > 0 && s.ports.Media.Usage != nil && strings.TrimSpace(run.AgentTurnID) != "" {
		maxMicro, convErr := agentbudget.CreditsToMicrocredits(run.MaxCredits)
		if convErr == nil && maxMicro > 0 {
			usage, usageErr := s.ports.Media.Usage.TurnUsage(ctx, batch.UserID, run.AgentTurnID)
			if usageErr != nil {
				return errors.New("无法核实本轮积分预算占用")
			}
			if usage.HeldCreditsMicrocredits+price.ReservedAmount > maxMicro {
				return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮积分预算不足，未提交")
			}
		}
	}
	return nil
}

// observeMediaBatchItem 观察批次单条已提交任务并调用 ReconcileMedia 回写画布节点。
func (s *Service) observeMediaBatchItem(ctx context.Context, batch *agentmodel.MediaBatch, item *mediabatch.BatchItem) (string, string, bool, error) {
	taskID := strings.TrimSpace(item.TaskID)
	if taskID == "" {
		return agentdto.MediaBatchItemFailed, "缺少任务 ID", true, nil
	}
	attemptKey := kernel.FirstNonEmpty(strings.TrimSpace(item.ClientTaskID), fmt.Sprintf("batch:%s:%d:%d", batch.ID, item.Index, item.Attempts))
	ec := &tools.ExecContext{
		Ctx:       ctx,
		UserID:    batch.UserID,
		ProjectID: batch.ProjectID,
		RunID:     batch.RunID,
		// 按批次/条目/尝试/任务隔离 CallID，防止不同条目或与建单阶段碰撞画布 mutationID 幂等收据。
		CallID: fmt.Sprintf("observe:%s:%d:%d:%s", batch.ID, item.Index, item.Attempts, taskID),
	}
	res, _, err := s.registry.ReconcileMedia(ec, item.NodeID, attemptKey, taskID)
	if err != nil {
		return "", "", false, err
	}
	if inProgress, _ := res["inProgress"].(bool); inProgress {
		return "", "", false, nil
	}
	if ok, _ := res["ok"].(bool); ok {
		return agentdto.MediaBatchItemSucceeded, "", true, nil
	}
	errMsg := kernel.FirstNonEmpty(stringValue(res["message"]), stringValue(res["code"]), "媒体任务未成功")
	return agentdto.MediaBatchItemFailed, errMsg, true, nil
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

// wakeRunAfterMediaBatch 在 canary_done 或 done 时把批次汇总结果写入活跃等待调用并唤醒未终态 Run；
// 优先按 batch_id 定位当前活跃 WaitingCall（兼容 media_batch_control continue/retry 新建的等待行），
// 严格校验 UpdateRunCAS ok，冲突时回滚绝不发孤立事件；若 Run 已取消/失败则绝不唤醒。
func (s *Service) wakeRunAfterMediaBatch(ctx context.Context, batch *agentmodel.MediaBatch, reason string) {
	if batch == nil || strings.TrimSpace(batch.RunID) == "" {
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
		if agentservice.IsWaitingStatus(latest.Status) && latest.WaitingCallID == w.ID {
			if err := emit(agentdto.EventRunStatus, agentdto.RunStatusPayload{
				Status:   agentdto.RunStatusQueued,
				Revision: latest.Revision + 1,
			}); err != nil {
				return err
			}
			updated, casErr := tx.UpdateRunCAS(ctx, latest.ID, latest.Revision, map[string]any{
				"status":     agentdto.RunStatusQueued,
				"revision":   latest.Revision + 1,
				"updated_at": now,
			})
			if casErr != nil {
				return casErr
			}
			if !updated {
				return ErrStaleLease
			}
			wake = true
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

// executeMediaBatchTool 处理 Bridge /tool 的 generate_media_batch 调用。
// 统一经 payment.Service.ResolveTurn + payment.EvaluateBatchAuthorization 获取真实轮次已用额度并裁决是否自动放行。
func (s *Service) executeMediaBatchTool(
	ctx context.Context,
	fence agentdto.RunLeaseFence,
	run *agentdto.AgentRun,
	callID string,
	args map[string]any,
	permission agentdto.SessionPermission,
	policyRevision int64,
) (agentdto.BridgeToolResponse, error) {
	if s.mediaBatch == nil {
		res := agentservice.ToolErrorResult("media_batch_unavailable", "批量媒体服务未就绪", agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		return s.finishToolFailureResult(ctx, fence, callID, "generate_media_batch", res, nil)
	}
	rawArgs, _ := json.Marshal(args)
	var decoded struct {
		Mode              string                        `json:"mode"`
		Items             []mediabatch.PrepareItemInput `json:"items"`
		Concurrency       int                           `json:"concurrency"`
		Canary            bool                          `json:"canary"`
		MaxRetriesPerItem *int                          `json:"maxRetriesPerItem"`
		LogicalModelID    string                        `json:"logicalModelId"`
		ChannelID         string                        `json:"channelId"`
		ModelKey          string                        `json:"modelKey"`
	}
	if err := json.Unmarshal(rawArgs, &decoded); err != nil {
		res := agentservice.ToolErrorResult("invalid_arguments", "generate_media_batch 参数无效", agentdto.ErrorClassInvalidArguments, agentdto.RequiredActionFixArguments)
		return s.finishToolFailureResult(ctx, fence, callID, "generate_media_batch", res, nil)
	}
	parentIntent := agentdto.ActionIntent{
		UserID: run.UserID, ProjectID: run.ProjectID, ConversationID: run.ConversationID,
		Runtime: "api", RunID: run.ID, CallID: callID, Tool: "generate_media_batch",
	}
	turn, turnErr := s.paymentSvc.ResolveTurn(ctx, parentIntent, payment.MediaProposal{}, permission, &fence)
	if turnErr != nil {
		if errors.Is(turnErr, payment.ErrStaleLease) {
			return agentdto.BridgeToolResponse{}, ErrStaleLease
		}
		res := agentservice.ToolErrorResult("agent_budget_exceeded", turnErr.Error(), agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		return s.finishToolFailureResult(ctx, fence, callID, "generate_media_batch", res, nil)
	}
	approvalID := "apv-" + uuid.NewString()
	selection := agentdto.ModelSelection{
		LogicalModelID: strings.TrimSpace(decoded.LogicalModelID),
		ChannelID:      strings.TrimSpace(decoded.ChannelID),
		ModelKey:       strings.TrimSpace(decoded.ModelKey),
	}
	cleanOpts := mediabatch.CleanMediaOptions(args)
	prepared, err := s.mediaBatch.Prepare(ctx, mediabatch.PrepareInput{
		UserID:                  run.UserID,
		ProjectID:               run.ProjectID,
		ConversationID:          run.ConversationID,
		RunID:                   run.ID,
		CallID:                  callID,
		ApprovalID:              approvalID,
		Mode:                    decoded.Mode,
		Items:                   decoded.Items,
		Concurrency:             decoded.Concurrency,
		Canary:                  decoded.Canary,
		MaxRetriesPerItem:       decoded.MaxRetriesPerItem,
		Selection:               selection,
		Options:                 cleanOpts,
		AgentTurnID:             run.AgentTurnID,
		MaxCreditsMicrocredits:  turn.MaxCreditsMicrocredits,
		UsedCreditsMicrocredits: turn.HeldCreditsMicrocredits,
		MaxGenerationTasks:      turn.MaxGenerationTasks,
		UsedGenerationTasks:     turn.UsedTasks,
		MaxVideoSeconds:         turn.MaxVideoSeconds,
		UsedVideoSeconds:        turn.UsedVideoSecs,
	})
	if err != nil {
		res := agentservice.ToolErrorResult("invalid_arguments", err.Error(), agentdto.ErrorClassInvalidArguments, agentdto.RequiredActionFixArguments)
		return s.finishToolFailureResult(ctx, fence, callID, "generate_media_batch", res, nil)
	}
	now := time.Now().UTC()
	multiplier := 1 + prepared.Batch.MaxRetries
	authDecision, authErr := payment.EvaluateBatchAuthorization(
		permission,
		turn,
		prepared.CapMicrocredits,
		prepared.Batch.TotalItems*multiplier,
		prepared.TotalVideoSecs*multiplier,
	)
	if authErr != nil {
		res := agentservice.ToolErrorResult("invalid_arguments", authErr.Error(), agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		return s.finishToolFailureResult(ctx, fence, callID, "generate_media_batch", res, nil)
	}
	if authDecision.AutoExecute {
		if _, actErr := s.activateMediaBatch(ctx, prepared.Batch.ID); actErr != nil {
			res := agentservice.ToolErrorResult("media_batch_failed", actErr.Error(), agentdto.ErrorClassInternal, agentdto.RequiredActionReportToUser)
			return s.finishToolFailureResult(ctx, fence, callID, "generate_media_batch", res, nil)
		}
		var waitingCall *agentmodel.WaitingCall
		_, txErr := s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, row *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
			freshState, parseErr := parseRunState(row.StateJSON)
			if parseErr != nil {
				return nil, parseErr
			}
			w, waitErr := s.waitingEng.RegisterMediaWaitTx(ctx, waitingStoreAdapter{Store: tx}, waiting.RegisterMediaWaitInput{
				UserID:         run.UserID,
				ProjectID:      run.ProjectID,
				ConversationID: run.ConversationID,
				Runtime:        "api",
				Kind:           agentdto.WaitingCallKindMediaBatch,
				RunID:          run.ID,
				CallID:         callID,
				ToolName:       "generate_media_batch",
				BatchID:        prepared.Batch.ID,
				ArgumentsJSON:  string(rawArgs),
				ExpiresAt:      now.Add(6 * time.Hour),
				Now:            now,
			})
			if waitErr != nil {
				return nil, waitErr
			}
			waitingCall = w
			pending := pendingToolResult(agentdto.ToolPendingWaitingMedia, "批量媒体已自动放行，正在后台并发生成", map[string]any{
				"batchId": prepared.Batch.ID, "waitingCallId": w.ID, "total": prepared.Batch.TotalItems,
				"kind": agentdto.WaitingCallKindMediaBatch,
			})
			updates, settleErr := s.settlePreviousResumeTx(ctx, tx, row, freshState, emit, now)
			if settleErr != nil {
				return nil, settleErr
			}
			if _, err := tx.UpdateToolCallPending(ctx, run.ID, callID, w.ID, agentservice.EncodeToolResult(pending), fence.LeaseEpoch); err != nil {
				return nil, err
			}
			if err := emit(agentdto.EventToolPending, agentdto.ToolPendingPayload{
				CallID: callID, Name: "generate_media_batch", Code: agentdto.ToolPendingWaitingMedia,
				Summary: "批量媒体已自动放行，正在后台并发生成", WaitingCallID: w.ID, BatchID: prepared.Batch.ID,
				Kind: agentdto.WaitingCallKindMediaBatch,
			}); err != nil {
				return nil, err
			}
			if err := emit(agentdto.EventWaitingCall, waitingCallEventPayload(w)); err != nil {
				return nil, err
			}
			freshState.WaitingCallID = w.ID
			updates["waiting_call_id"] = w.ID
			updates["state_json"] = encodeRunState(freshState)
			return updates, nil
		})
		if txErr != nil {
			return agentdto.BridgeToolResponse{}, txErr
		}
		s.mediaBatch.Runner().Start(prepared.Batch.ID)
		pending := pendingToolResult(agentdto.ToolPendingWaitingMedia, "批量媒体已自动放行，正在后台并发生成", map[string]any{
			"batchId": prepared.Batch.ID, "waitingCallId": waitingIDOf(waitingCall), "total": prepared.Batch.TotalItems,
			"kind": agentdto.WaitingCallKindMediaBatch,
		})
		return toolResponseFromResult(pending, true), nil
	}
	summary := fmt.Sprintf("批量生成 %d 项 %s（并发 %d，总额封顶 %.4f 积分）", prepared.Batch.TotalItems, prepared.Batch.Mode, prepared.Batch.Concurrency, float64(prepared.CapMicrocredits)/1_000_000)
	cmdJSON := buildMediaBatchCommandJSON(prepared.Batch, prepared.Items, selection, cleanOpts, prepared.CapMicrocredits, summary)
	card, freezeErr := agentservice.FreezeAction(agentdto.ActionIntent{
		UserID: run.UserID, ProjectID: run.ProjectID, ConversationID: run.ConversationID,
		Runtime: "api", RunID: run.ID, CallID: callID, Tool: "generate_media_batch", Stage: "media",
		Version: 1, Revision: 1, PolicyRevision: policyRevision, PermissionVersion: permission.Version,
		Command: cmdJSON,
	}, now)
	if freezeErr != nil {
		return agentdto.BridgeToolResponse{}, freezeErr
	}
	card.Approval.ID = approvalID
	card.Approval.ExpiresAt = now.Add(30 * time.Minute)
	card.Attempt.UpdatedAt = now
	var waitingCall *agentmodel.WaitingCall
	_, stageErr := s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, dbRun *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		if err := tx.StageAction(ctx, &card); err != nil {
			return nil, err
		}
		freshState, parseErr := parseRunState(dbRun.StateJSON)
		if parseErr != nil {
			return nil, parseErr
		}
		updates, registered, waitErr := s.stageApprovalWaiting(ctx, tx, dbRun, freshState, emit, &card, now)
		if waitErr != nil {
			return nil, waitErr
		}
		waitingCall = registered
		return updates, nil
	})
	if stageErr != nil {
		return agentdto.BridgeToolResponse{}, stageErr
	}
	pending := pendingToolResult(agentdto.ToolPendingWaitingApproval, summary, map[string]any{
		"approvalId": approvalID, "waitingCallId": waitingIDOf(waitingCall), "batchId": prepared.Batch.ID,
		"formId": approvalID, "formVersion": card.Intent.Version, "kind": agentdto.WaitingCallKindApproval,
	})
	return toolResponseFromResult(pending, true), nil
}

// executeMediaBatchControlTool 处理 Bridge /tool 的 media_batch_control 调用：
// continue / retry 严格在单事务内原子完成批次推进 + 创建 WaitingCall(kind="media_batch") + Run 绑定等待指针，
// 事务提交成功后才显式调用 Runner.Start，物理根绝先 Start 后建 WaitingCall 的竞态。
func (s *Service) executeMediaBatchControlTool(
	ctx context.Context,
	fence agentdto.RunLeaseFence,
	run *agentdto.AgentRun,
	callID string,
	args map[string]any,
) (agentdto.BridgeToolResponse, error) {
	if s.mediaBatch == nil {
		res := agentservice.ToolErrorResult("media_batch_unavailable", "批量媒体服务未就绪", agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		return s.finishToolFailureResult(ctx, fence, callID, "media_batch_control", res, nil)
	}
	rawArgs, _ := json.Marshal(args)
	var decoded struct {
		Action  string                        `json:"action"`
		BatchID string                        `json:"batchId"`
		Items   []mediabatch.ControlItemInput `json:"items"`
	}
	if err := json.Unmarshal(rawArgs, &decoded); err != nil {
		res := agentservice.ToolErrorResult("invalid_arguments", "media_batch_control 参数无效", agentdto.ErrorClassInvalidArguments, agentdto.RequiredActionFixArguments)
		return s.finishToolFailureResult(ctx, fence, callID, "media_batch_control", res, nil)
	}
	preparedCtrl, err := s.mediaBatch.PrepareControl(ctx, mediabatch.ControlInput{
		UserID: run.UserID, ProjectID: run.ProjectID, RunID: run.ID,
		BatchID: decoded.BatchID, Action: decoded.Action, Items: decoded.Items,
	})
	if err != nil {
		res := agentservice.ToolErrorResult("invalid_arguments", err.Error(), agentdto.ErrorClassInvalidArguments, agentdto.RequiredActionFixArguments)
		return s.finishToolFailureResult(ctx, fence, callID, "media_batch_control", res, nil)
	}
	if preparedCtrl.Action == "continue" || preparedCtrl.Action == "retry" {
		now := time.Now().UTC()
		var ctrlRes *mediabatch.ControlResult
		var waitingCall *agentmodel.WaitingCall
		_, txErr := s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, row *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
			freshState, parseErr := parseRunState(row.StateJSON)
			if parseErr != nil {
				return nil, parseErr
			}
			committedRes, commitErr := s.mediaBatch.CommitControl(ctx, tx, preparedCtrl)
			if commitErr != nil {
				return nil, commitErr
			}
			ctrlRes = committedRes
			w, waitErr := s.waitingEng.RegisterMediaWaitTx(ctx, waitingStoreAdapter{Store: tx}, waiting.RegisterMediaWaitInput{
				UserID:         run.UserID,
				ProjectID:      run.ProjectID,
				ConversationID: run.ConversationID,
				Runtime:        "api",
				Kind:           agentdto.WaitingCallKindMediaBatch,
				RunID:          run.ID,
				CallID:         callID,
				ToolName:       "media_batch_control",
				BatchID:        ctrlRes.BatchID,
				ArgumentsJSON:  string(rawArgs),
				ExpiresAt:      now.Add(6 * time.Hour),
				Now:            now,
			})
			if waitErr != nil {
				return nil, waitErr
			}
			waitingCall = w
			pending := pendingToolResult(agentdto.ToolPendingWaitingMedia, "批次已继续执行，正在等待完成", map[string]any{
				"batchId": ctrlRes.BatchID, "waitingCallId": w.ID, "kind": agentdto.WaitingCallKindMediaBatch,
			})
			updates, settleErr := s.settlePreviousResumeTx(ctx, tx, row, freshState, emit, now)
			if settleErr != nil {
				return nil, settleErr
			}
			if _, err := tx.UpdateToolCallPending(ctx, run.ID, callID, w.ID, agentservice.EncodeToolResult(pending), fence.LeaseEpoch); err != nil {
				return nil, err
			}
			if err := emit(agentdto.EventToolPending, agentdto.ToolPendingPayload{
				CallID: callID, Name: "media_batch_control", Code: agentdto.ToolPendingWaitingMedia,
				Summary: "批次已继续执行，正在等待完成", WaitingCallID: w.ID, BatchID: ctrlRes.BatchID,
				Kind: agentdto.WaitingCallKindMediaBatch,
			}); err != nil {
				return nil, err
			}
			if err := emit(agentdto.EventWaitingCall, waitingCallEventPayload(w)); err != nil {
				return nil, err
			}
			freshState.WaitingCallID = w.ID
			updates["waiting_call_id"] = w.ID
			updates["state_json"] = encodeRunState(freshState)
			return updates, nil
		})
		if txErr != nil {
			var appErr *kernel.AppError
			if errors.As(txErr, &appErr) {
				res := agentservice.ToolErrorResult("invalid_arguments", appErr.Message, agentdto.ErrorClassStateConflict, agentdto.RequiredActionRetry)
				return s.finishToolFailureResult(ctx, fence, callID, "media_batch_control", res, nil)
			}
			return agentdto.BridgeToolResponse{}, txErr
		}
		// 仅在单事务提交成功后推送进度事件并显式启动托管 Runner。
		s.mediaBatch.AfterCommitControl(ctx, preparedCtrl)
		if ctrlRes != nil && ctrlRes.ShouldStartRunner {
			s.mediaBatch.Runner().Start(ctrlRes.BatchID)
		}
		pending := pendingToolResult(agentdto.ToolPendingWaitingMedia, "批次已继续执行，正在等待完成", map[string]any{
			"batchId": ctrlRes.BatchID, "waitingCallId": waitingIDOf(waitingCall), "kind": agentdto.WaitingCallKindMediaBatch,
		})
		return toolResponseFromResult(pending, true), nil
	}
	ctrlRes, err := s.mediaBatch.CommitControl(ctx, s.store, preparedCtrl)
	if err != nil {
		res := agentservice.ToolErrorResult("invalid_arguments", err.Error(), agentdto.ErrorClassInvalidArguments, agentdto.RequiredActionFixArguments)
		return s.finishToolFailureResult(ctx, fence, callID, "media_batch_control", res, nil)
	}
	s.mediaBatch.AfterCommitControl(ctx, preparedCtrl)
	resMap := map[string]any{"ok": true, "batch": ctrlRes}
	actual, _, writeErr := s.writeToolTerminal(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, callID, "media_batch_control", resMap, nil)
	if writeErr != nil {
		return agentdto.BridgeToolResponse{}, writeErr
	}
	return toolResponseFromResult(actual, false), nil
}
