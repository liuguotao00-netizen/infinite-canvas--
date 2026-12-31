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
	toolName, args, err := mediabatch.BuildItemToolArgs(batch.Mode, item)
	if err != nil {
		return "", err
	}
	clientTaskID := strings.TrimSpace(item.ClientTaskID)
	if clientTaskID == "" {
		clientTaskID = fmt.Sprintf("batch:%s:%d:%d", batch.ID, item.Index, item.Attempts)
		item.ClientTaskID = clientTaskID
	}
	if item.Attempts > 1 {
		resetStaleRetryLoadingNode(ctx, s.ports.Workspace.Canvas, batch, item.NodeID, item.Index, clientTaskID)
	}
	preview, err := (servicePaymentExecutor{svc: s}).PreviewMedia(ctx, payment.MediaPreviewInput{
		Parent: agentdto.ActionIntent{
			UserID: batch.UserID, ProjectID: batch.ProjectID, RunID: batch.RunID,
			CallID: fmt.Sprintf("%s:item:%d:%d", batch.CallID, item.Index, item.Attempts),
		},
		Tool: toolName, Selection: item.Selection, Args: args,
	})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(preview.Request.Mode) == "" && strings.TrimSpace(preview.Request.Prompt) == "" {
		return "", errors.New(kernel.FirstNonEmpty(stringValue(preview.Result["message"]), "提交前预检未通过"))
	}
	req := preview.Request
	req.IdempotencyKey = clientTaskID
	req.ClientTaskID = clientTaskID
	mediabatch.AlignPreviewOperations(preview.Operations, clientTaskID, item.CreateNode)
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
	// 外部批次（RunID==""）将关联的外部 TurnBudget 写入建单请求，使累计积分/任务数/视频秒数真实计入 TurnUsage 账本。
	if strings.TrimSpace(batch.RunID) == "" {
		if extBudget, found, bErr := s.store.GetTurnBudget(ctx, agentdto.ExternalTurnBudgetScopeKey(batch.UserID, batch.ProjectID, batch.ConversationID)); bErr == nil && found && extBudget != nil {
			req.AgentTurnID = strings.TrimSpace(extBudget.AgentTurnID)
			if extBudget.MaxCreditsMicrocredits > 0 {
				req.MaxCredits = float64(extBudget.MaxCreditsMicrocredits) / 1_000_000
			}
			req.MaxGenerationTasks = extBudget.MaxGenerationTasks
			req.MaxVideoSeconds = extBudget.MaxVideoSeconds
		}
	}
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
	res, err := s.ports.Media.Media.CreateAndWaitTask(ctx, req, func(id string) { createdTaskID = strings.TrimSpace(id) })
	if err != nil {
		item.CanAutoRetry, item.ForbidAutoRetry = mediabatch.ClassifyTaskFactsAutoRetry(res.TaskFacts, res.Billing, res.Error)
		return "", err
	}
	taskID := kernel.FirstNonEmpty(createdTaskID, strings.TrimSpace(res.TaskID))
	if taskID == "" {
		item.CanAutoRetry, item.ForbidAutoRetry = mediabatch.ClassifyTaskFactsAutoRetry(res.TaskFacts, res.Billing, res.Error)
		return "", errors.New(kernel.FirstNonEmpty(res.Error, "未返回任务 ID"))
	}
	if strings.TrimSpace(batch.RunID) != "" {
		if incErr := (paymentStoreAdapter{Store: s.store}).IncrementRunMediaCountTx(ctx, batch.RunID, 1, item.DurationSeconds); incErr != nil {
			s.logger.Warn("increment run media count after batch item submit failed", "run_id", batch.RunID, "batch_id", batch.ID, "err", incErr)
		}
	}
	return taskID, nil
}

// verifyBatchItemTurnBudget 在批量单条提交前复核 Run 存活态与轮次预算（积分、任务数、视频秒数）。
// 外部无内部 Run 的批次同样读取对应的外部 TurnBudget + TurnUsage 累计账本，防止多批并发击穿会话硬上限。
func (s *Service) verifyBatchItemTurnBudget(ctx context.Context, batch *agentmodel.MediaBatch, item *mediabatch.BatchItem, price agentdto.MediaPrice) error {
	if batch == nil {
		return nil
	}
	if strings.TrimSpace(batch.RunID) == "" {
		scopeKey := agentdto.ExternalTurnBudgetScopeKey(batch.UserID, batch.ProjectID, batch.ConversationID)
		extBudget, found, err := s.store.GetTurnBudget(ctx, scopeKey)
		if err != nil {
			return err
		}
		if !found || extBudget == nil {
			return nil
		}
		if s.ports.Media.Usage != nil && strings.TrimSpace(extBudget.AgentTurnID) != "" {
			usage, usageErr := s.ports.Media.Usage.TurnUsage(ctx, batch.UserID, extBudget.AgentTurnID)
			if usageErr != nil {
				return errors.New("无法核实本轮外部积分预算占用")
			}
			if extBudget.MaxGenerationTasks > 0 && usage.MediaTasks >= extBudget.MaxGenerationTasks {
				return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮生成任务数量上限已用尽")
			}
			if extBudget.MaxVideoSeconds > 0 && item.DurationSeconds > 0 && usage.VideoSeconds+item.DurationSeconds > extBudget.MaxVideoSeconds {
				return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮视频生成总秒数超出上限")
			}
			if !price.IsFree() && extBudget.MaxCreditsMicrocredits > 0 && usage.HeldCreditsMicrocredits+price.ReservedAmount > extBudget.MaxCreditsMicrocredits {
				return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮积分预算不足，未提交")
			}
		}
		return nil
	}
	run, found, err := s.store.GetRun(ctx, batch.RunID)
	if err != nil {
		return err
	}
	if !found || run == nil || agentservice.IsTerminalStatus(run.Status) {
		return errors.New("所属 Run 已结束，停止提交新条目")
	}
	if state, parseErr := parseRunState(run.StateJSON); parseErr == nil && state != nil {
		if run.MaxGenerationTasks > 0 && state.GeneratedMediaTasks >= run.MaxGenerationTasks {
			return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮生成任务数量上限已用尽")
		}
		if run.MaxVideoSeconds > 0 && item.DurationSeconds > 0 && state.GeneratedVideoSecs+item.DurationSeconds > run.MaxVideoSeconds {
			return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮视频生成总秒数超出上限")
		}
	}
	if !price.IsFree() && run.MaxCredits > 0 && s.ports.Media.Usage != nil && strings.TrimSpace(run.AgentTurnID) != "" {
		if maxMicro, convErr := agentbudget.CreditsToMicrocredits(run.MaxCredits); convErr == nil && maxMicro > 0 {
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
		Ctx: ctx, UserID: batch.UserID, ProjectID: batch.ProjectID, RunID: batch.RunID,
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
	item.CanAutoRetry, item.ForbidAutoRetry = mediabatch.ClassifyTaskFactsAutoRetry(mapFromAny(res["taskFacts"]), mapFromAny(res["billing"]), stringValue(res["code"])+" "+errMsg)
	return agentdto.MediaBatchItemFailed, errMsg, true, nil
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
		GroupTitle        string                        `json:"groupTitle"`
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
	cleanOpts := mediabatch.CleanMediaOptions(args)
	runMediaPrefs := decodeModelSelection(run.ModelSelectionJSON).Media
	mediabatch.ApplyVideoPreferenceDefaults(decoded.Mode, cleanOpts, runMediaPrefs)
	selection := mediabatch.ResolveBatchModelSelection(ctx, s.ports.Media.Catalog, run.UserID, decoded.Mode, runMediaPrefs, agentdto.ModelSelection{
		LogicalModelID: strings.TrimSpace(decoded.LogicalModelID),
		ChannelID:      strings.TrimSpace(decoded.ChannelID),
		ModelKey:       strings.TrimSpace(decoded.ModelKey),
	}, cleanOpts)
	prepared, err := s.mediaBatch.Prepare(ctx, mediabatch.PrepareInput{
		UserID:                  run.UserID,
		ProjectID:               run.ProjectID,
		ConversationID:          run.ConversationID,
		RunID:                   run.ID,
		CallID:                  callID,
		ApprovalID:              approvalID,
		Mode:                    decoded.Mode,
		GroupTitle:              decoded.GroupTitle,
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
		// 严格反转激活顺序（P1-4）：先在 Fenced 事务内校验 RunLeaseFence 并登记 WaitingCall(kind="media_batch")，
		// 事务提交后再调用 activateMediaBatch 物化画布节点并启动 Runner，杜绝失租场景下的无 Fence 画布脏写。
		var waitingCall *agentmodel.WaitingCall
		_, txErr := s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, row *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
			freshState, parseErr := parseRunState(row.StateJSON)
			if parseErr != nil {
				return nil, parseErr
			}
			updates, settleErr := s.settlePreviousResumeTx(ctx, tx, row, freshState, emit, now)
			if settleErr != nil {
				return nil, settleErr
			}
			w, err := stageMediaBatchWaitingTx(ctx, tx, s.waitingEng, fence.LeaseEpoch, row, freshState, updates, emit, mediaBatchWaitSpec{
				CallID: callID, ToolName: "generate_media_batch", BatchID: prepared.Batch.ID,
				ArgumentsJSON: string(rawArgs), Summary: "批量媒体已自动放行，正在后台并发生成",
				Total: prepared.Batch.TotalItems, Now: now,
			})
			if err != nil {
				return nil, err
			}
			waitingCall = w
			return updates, nil
		})
		if txErr != nil {
			return agentdto.BridgeToolResponse{}, txErr
		}
		if _, actErr := s.activateMediaBatch(ctx, prepared.Batch.ID); actErr != nil {
			// 使用脱离原请求取消链的独立短超时上下文执行回滚，防止 ctx 取消/超时吞错致 WaitingCall 残留卡死 6 小时。
			cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cleanupCancel()
			failNow := time.Now().UTC()
			for idx := range prepared.Items {
				prepared.Items[idx].Status = agentdto.MediaBatchItemFailed
				prepared.Items[idx].Error = actErr.Error()
				prepared.Items[idx].UpdatedAt = failNow
			}
			failedItemsJSON, _ := mediabatch.EncodeItems(prepared.Items)
			if _, casErr := s.store.UpdateMediaBatchCAS(cleanupCtx, prepared.Batch.ID, prepared.Batch.Revision, map[string]any{
				"phase":      agentdto.MediaBatchPhaseDone,
				"items_json": failedItemsJSON,
				"updated_at": failNow,
			}); casErr != nil {
				s.logger.Error("rollback media batch phase after activate failure failed", "run_id", fence.RunID, "batch_id", prepared.Batch.ID, "err", casErr)
			}
			if waitingCall != nil {
				if _, rbErr := s.withFencedRunTx(cleanupCtx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, row *agentdto.AgentRun, _ func(string, any) error) (map[string]any, error) {
					if _, cancelErr := tx.CancelWaitingCall(cleanupCtx, waitingCall.ID, agentdto.WaitingCallStatusCancelled, actErr.Error(), failNow); cancelErr != nil {
						return nil, cancelErr
					}
					updates := map[string]any{}
					if strings.TrimSpace(row.WaitingCallID) == waitingCall.ID {
						nextHeadID := ""
						if _, actives, listErr := s.waitingEng.ActiveWaitingCallsForRun(cleanupCtx, waitingStoreAdapter{Store: tx}, fence.RunID); listErr == nil {
							for _, activeW := range actives {
								if activeW.ID != waitingCall.ID {
									nextHeadID = activeW.ID
									break
								}
							}
						}
						updates["waiting_call_id"] = nextHeadID
						if st, parseErr := parseRunState(row.StateJSON); parseErr == nil && st != nil {
							st.WaitingCallID = nextHeadID
							updates["state_json"] = encodeRunState(st)
						}
					}
					return updates, nil
				}); rbErr != nil {
					s.logger.Error("rollback media batch waiting call after activate failure failed", "run_id", fence.RunID, "batch_id", prepared.Batch.ID, "waiting_call_id", waitingCall.ID, "err", rbErr)
				}
			}
			res := agentservice.ToolErrorResult("media_batch_failed", actErr.Error(), agentdto.ErrorClassInternal, agentdto.RequiredActionReportToUser)
			return s.finishToolFailureResult(cleanupCtx, fence, callID, "generate_media_batch", res, nil)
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
			updates, settleErr := s.settlePreviousResumeTx(ctx, tx, row, freshState, emit, now)
			if settleErr != nil {
				return nil, settleErr
			}
			w, err := stageMediaBatchWaitingTx(ctx, tx, s.waitingEng, fence.LeaseEpoch, row, freshState, updates, emit, mediaBatchWaitSpec{
				CallID: callID, ToolName: "media_batch_control", BatchID: ctrlRes.BatchID,
				ArgumentsJSON: string(rawArgs), Summary: "批次已继续执行，正在等待完成", Now: now,
			})
			if err != nil {
				return nil, err
			}
			waitingCall = w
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

type mediaBatchWaitSpec struct {
	CallID        string
	ToolName      string
	BatchID       string
	ArgumentsJSON string
	Summary       string
	Total         int
	Now           time.Time
}

// stageMediaBatchWaitingTx 统一登记 media_batch 等待行并写入 tool_pending / waiting_call 与 Run 等待指针。
func stageMediaBatchWaitingTx(
	ctx context.Context,
	tx *repository.Store,
	waitingEng *waiting.Engine,
	leaseEpoch int64,
	row *agentdto.AgentRun,
	freshState *runState,
	updates map[string]any,
	emit func(string, any) error,
	spec mediaBatchWaitSpec,
) (*agentmodel.WaitingCall, error) {
	w, err := waitingEng.RegisterMediaWaitTx(ctx, waitingStoreAdapter{Store: tx}, waiting.RegisterMediaWaitInput{
		UserID: row.UserID, ProjectID: row.ProjectID, ConversationID: row.ConversationID,
		Runtime: "api", Kind: agentdto.WaitingCallKindMediaBatch,
		RunID: row.ID, CallID: spec.CallID, ToolName: spec.ToolName,
		BatchID: spec.BatchID, ArgumentsJSON: spec.ArgumentsJSON,
		ExpiresAt: spec.Now.Add(6 * time.Hour), Now: spec.Now,
	})
	if err != nil {
		return nil, err
	}
	extra := map[string]any{
		"batchId": spec.BatchID, "waitingCallId": w.ID, "kind": agentdto.WaitingCallKindMediaBatch,
	}
	if spec.Total > 0 {
		extra["total"] = spec.Total
	}
	pending := pendingToolResult(agentdto.ToolPendingWaitingMedia, spec.Summary, extra)
	if _, err := tx.UpdateToolCallPending(ctx, row.ID, spec.CallID, w.ID, agentservice.EncodeToolResult(pending), leaseEpoch); err != nil {
		return nil, err
	}
	if err := emit(agentdto.EventToolPending, agentdto.ToolPendingPayload{
		CallID: spec.CallID, Name: spec.ToolName, Code: agentdto.ToolPendingWaitingMedia,
		Summary: spec.Summary, WaitingCallID: w.ID, BatchID: spec.BatchID,
		Kind: agentdto.WaitingCallKindMediaBatch,
	}); err != nil {
		return nil, err
	}
	if err := emit(agentdto.EventWaitingCall, waitingCallEventPayload(w)); err != nil {
		return nil, err
	}
	if !containsString(freshState.WaitingCallIDs, w.ID) {
		freshState.WaitingCallIDs = append(freshState.WaitingCallIDs, w.ID)
	}
	keepHead := false
	if curID := strings.TrimSpace(row.WaitingCallID); curID != "" && curID != w.ID {
		if curW, found, loadErr := tx.GetWaitingCallByID(ctx, curID); loadErr == nil && found && curW != nil &&
			curW.RunID == row.ID && curW.Status == agentdto.WaitingCallStatusWaiting {
			keepHead = true
		}
	}
	if !keepHead {
		freshState.WaitingCallID = w.ID
		updates["waiting_call_id"] = w.ID
	} else {
		freshState.WaitingCallID = strings.TrimSpace(row.WaitingCallID)
	}
	updates["state_json"] = encodeRunState(freshState)
	return w, nil
}
