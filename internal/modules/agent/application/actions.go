package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/agent/application/payment"
	"mfncanvas/internal/modules/agent/application/toolgate"
	"mfncanvas/internal/modules/agent/application/tools"
	"mfncanvas/internal/modules/agent/application/waiting"
	"mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/canvascap"
)

type frozenCanvas struct {
	Operations []map[string]any `json:"operations"`
	Result     map[string]any   `json:"result"`
	// BatchTools 在冻结 apply_canvas_batch 时持久化全部子工具名，确保审批批准执行前可复核禁用策略（P1-5）。
	BatchTools []string `json:"batchTools,omitempty"`
	// RenameTo 只在实际执行成功后由统一提交路径应用，避免审批预览阶段修改项目标题。
	RenameTo   string `json:"renameTo,omitempty"`
	LeaseOwner string `json:"leaseOwner,omitempty"`
	LeaseEpoch int64  `json:"leaseEpoch,omitempty"`
}

// ListActions 重新检查当前主体画布权限，不以旧审批记录作为访问凭据。
func (s *Service) ListActions(ctx context.Context, user, project, conversation string) ([]dto.ActionCard, error) {
	if project == "" || conversation == "" {
		return nil, kernel.BadRequest("缺少项目或会话")
	}
	if access, ok := s.ports.Workspace.Canvas.(dto.CanvasAccessPort); ok {
		if err := access.CheckProjectAccess(ctx, user, project); err != nil {
			return nil, err
		}
		return s.store.ActionCards(ctx, user, project, conversation, "")
	}
	p, err := s.ports.Workspace.Canvas.GetProject(ctx, user, project)
	if err != nil {
		return nil, err
	}
	if p.ID != project {
		return nil, kernel.BadRequest("项目不匹配")
	}
	return s.store.ActionCards(ctx, user, project, conversation, "")
}

func (s *Service) recordApprovalDecisionMetric(actor, decision string) {
	if s.metrics == nil || s.metrics.AgentApprovalDecisions == nil {
		return
	}
	s.metrics.AgentApprovalDecisions.WithLabelValues(actor, decision).Inc()
}

// DecideAction 在登录用户入口消费一次决定；用户入口只能产生人工来源授权。
func (s *Service) DecideAction(ctx context.Context, user string, d dto.ActionDecision) (dto.ActionCard, error) {
	return s.decideAction(ctx, user, d, payment.AuthorizationManual)
}

// decideAction 区分人工与自动来源；自动来源只能由服务端授权决策调用，客户端幂等键前缀不决定来源。
func (s *Service) decideAction(ctx context.Context, user string, d dto.ActionDecision, source string) (dto.ActionCard, error) {
	var zero dto.ActionCard
	if d.ApprovalID == "" || strings.TrimSpace(d.Key) == "" || len(d.Key) > 100 || (d.Decision != "approved" && d.Decision != "rejected" && d.Decision != "cancelled" && d.Decision != "observe") {
		return zero, kernel.BadRequest("无效审批决定")
	}
	if err := s.requireActiveAccount(ctx, user); err != nil {
		return zero, err
	}
	load := func() (dto.ActionCard, error) {
		rows, err := s.store.ActionCards(ctx, user, d.ProjectID, d.ConversationID, d.ApprovalID)
		if err != nil {
			return zero, err
		}
		if len(rows) != 1 || rows[0].Intent.Version != d.Version || rows[0].Intent.Digest != d.Digest {
			return zero, kernel.BadRequest("审批版本或归属不匹配")
		}
		return rows[0], nil
	}
	c, err := load()
	if err != nil {
		return zero, err
	}
	i := c.Intent
	defer func() {
		if i.UserID != "" && i.ProjectID != "" && i.ConversationID != "" {
			ctx2, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			s.refreshProjectCheckpoint(ctx2, user, i.ProjectID, i.ConversationID)
		}
	}()
	p, err := s.ports.Workspace.Canvas.GetProject(ctx, user, i.ProjectID)
	if err != nil {
		return zero, err
	}
	if p.ID != i.ProjectID {
		return zero, kernel.BadRequest("画布不可用")
	}
	access, err := s.store.Permission(ctx, user, i.ProjectID, i.ConversationID)
	if err != nil {
		return zero, err
	}
	if d.Decision == "observe" {
		if access.Mode == "read_only" || access.Version != i.PermissionVersion {
			return zero, kernel.BadRequest("会话只读，禁止补写")
		}
		if i.Runtime == "api" {
			r, ok, e := s.store.GetRun(ctx, i.RunID)
			if e != nil {
				return zero, e
			}
			if !ok || r.Status == "cancelled" || r.Status == "failed" {
				return zero, kernel.BadRequest("执行已取消，仅可查看任务")
			}
		}
		if c.Approval.State != "approved" || (i.Stage != "media" && i.Stage != "canvas") {
			return zero, kernel.BadRequest("无可核对的授权")
		}
		if c.Attempt.State == "completed" || c.Attempt.State == "failed" {
			return c, nil
		}
		policy, e := s.loadToolPolicy(ctx, i.RunID, user, "approval")
		if e != nil {
			return zero, e
		}
		for _, n := range policy.DisabledTools {
			if n == i.Tool {
				return zero, kernel.BadRequest("工具已停用，无法补写或恢复")
			}
		}
		if i.Stage == "canvas" {
			result, e := s.observeCanvasAction(ctx, &c, p)
			if e != nil {
				return zero, e
			}
			if e = s.persistCanvasObservation(ctx, &c, result); e != nil {
				return zero, e
			}
			loaded, e := load()
			if e == nil {
				s.finishApprovalWaiting(ctx, &loaded, "approved", loaded.Attempt.State == "completed", loaded.Attempt.State, result)
			}
			return loaded, e
		}
		if c.Attempt.State != "claimed" && c.Attempt.State != dto.AttemptStateRunning && c.Attempt.State != "unconfirmed" {
			return zero, kernel.BadRequest("尚无已提交的任务")
		}
		var cmd payment.Command
		if json.Unmarshal([]byte(i.Command), &cmd) != nil {
			return zero, kernel.BadRequest("命令损坏")
		}
		ec := &tools.ExecContext{Ctx: ctx, RunID: i.RunID, CallID: "observe-" + c.Attempt.ID + "-" + fmt.Sprint(p.Revision), UserID: user, ProjectID: i.ProjectID, ConversationID: i.ConversationID}
		result, _, e := s.registry.ReconcileMedia(ec, cmd.Request.NodeID, cmd.Request.ClientTaskID, "")
		if e != nil {
			return zero, e
		}
		if e = s.paymentSvc.PersistDelivery(ctx, c, result, cmd); e != nil {
			return zero, e
		}
		loaded, e := load()
		if e == nil && loaded.Attempt.State != dto.AttemptStateRunning {
			executed, outcome, delivery := waiting.DeliveryApprovalOutcome(&loaded)
			s.finishApprovalWaiting(ctx, &loaded, "approved", executed, outcome, delivery)
		}
		return loaded, e
	}
	if c.Approval.State != "pending" {
		if c.Approval.State == "approved" && c.Attempt.State == "ready" && d.Decision == "approved" {
			// 已批准但尚未执行的恢复只重放同一授权，不把重新提交当作第二次决定。
			d.Key = c.Approval.DecisionKey
			d.Reason = c.Approval.Reason
		} else if c.Approval.DecisionKey != d.Key || c.Approval.State != d.Decision || c.Approval.Reason != d.Reason {
			if c.Approval.State == "invalidated" || c.Approval.State == "expired" || c.Approval.State == "superseded_by_node" {
				return c, nil
			}
			return zero, kernel.NewBusinessError("idempotency_key_conflict", "审批已有决定")
		}
	}
	if c.Approval.State != "pending" && c.Attempt.State != "ready" {
		return c, nil
	}
	now := time.Now().UTC()
	state := d.Decision
	var payCmd payment.Command
	var command frozenCanvas
	if !now.Before(c.Approval.ExpiresAt) {
		state = "expired"
	} else if state == "approved" {
		policy, e := s.loadToolPolicy(ctx, i.RunID, user, "approval")
		if e != nil {
			return zero, e
		}
		if access.Mode == "read_only" || access.Version != i.PermissionVersion || policy.Revision != i.PolicyRevision {
			state = "invalidated"
		}
		disabledSet := map[string]bool{}
		for _, name := range policy.DisabledTools {
			disabledSet[name] = true
			if name == i.Tool {
				state = "invalidated"
			}
		}
		if state == "approved" && i.Tool == "apply_canvas_batch" {
			for _, child := range toolgate.ExtractFrozenBatchChildTools(i.Command) {
				if disabledSet[child] {
					state = "invalidated"
					break
				}
			}
		}
		if i.Runtime == "api" {
			r, ok, e := s.store.GetRun(ctx, i.RunID)
			if e != nil {
				return zero, e
			}
			if !ok || r.UserID != user || r.ProjectID != i.ProjectID || r.ConversationID != i.ConversationID || r.Status == "cancelled" || r.Status == "failed" {
				state = "invalidated"
			}
		}
		// 只核验本次审批实际触及的对象/字段；其它节点或聊天变化不应阻止审批执行。
		if state == "approved" {
			switch i.Stage {
			case "media":
				if i.Tool != "generate_media_batch" {
					payCmd, err = s.paymentSvc.Verify(ctx, c, p)
					if err != nil {
						var appErr *kernel.AppError
						if errors.As(err, &appErr) && appErr.Reason == kernel.ReasonAgentBudgetExceeded {
							s.convergeRejectedPendingApproval(ctx, c, string(appErr.Reason), appErr.Message, now)
							return zero, err
						}
						state = "invalidated"
						d.Reason = kernel.FirstNonEmpty(d.Reason, err.Error(), "授权已失效")
					}
				}
			case "canvas":
				if json.Unmarshal([]byte(i.Command), &command) != nil || len(command.Operations) == 0 {
					state = "invalidated"
					d.Reason = kernel.FirstNonEmpty(d.Reason, "画布操作快照已损坏")
				} else if err := service.ValidateCanvasOperations(command.Operations, p.Nodes, p.Connections); err != nil {
					state = "invalidated"
					d.Reason = kernel.FirstNonEmpty(d.Reason, err.Error(), "画布状态已变更，审批已失效")
				}
			}
		}
	}
	if c.Approval.State == "pending" {
		decideErr := error(nil)
		if state == "approved" {
			// 决定事务内原子复核租约/停驻等待指针、权限版本与预算版本；失效时转 invalidated 并关闭未执行尝试。
			decideErr = s.store.DecideActionWithSourceChecked(ctx, user, d, state, source, now, s.decisionCheck(ctx, source, c))
			if errors.Is(decideErr, errDecisionInvalidated) {
				state = "invalidated"
				d.Reason = kernel.FirstNonEmpty(d.Reason, decisionInvalidatedReason(decideErr), "授权已失效")
				decideErr = s.store.DecideActionWithSource(ctx, user, d, state, source, now)
			}
		} else {
			decideErr = s.store.DecideActionWithSource(ctx, user, d, state, source, now)
		}
		if decideErr != nil {
			// 并发决定竞争 CAS 失败时重新读取：同一决定键/状态视为幂等，继续由 single-flight 领取续跑。
			if !errors.Is(decideErr, gorm.ErrRecordNotFound) {
				return zero, decideErr
			}
			latest, loadErr := load()
			if loadErr != nil {
				return zero, loadErr
			}
			if latest.Approval.State != state || latest.Approval.DecisionKey != d.Key {
				return zero, kernel.NewBusinessError("idempotency_key_conflict", "审批已有决定")
			}
			c = latest
			i = c.Intent
		}
	} else if c.Approval.State == "approved" && c.Attempt.State == "ready" && state == "expired" {
		if err := s.store.ExpireApprovedAction(ctx, c.Approval.ID, c.Intent.ID, now); err != nil {
			if latest, readErr := load(); readErr == nil && latest.Approval.State == "expired" {
				s.recordApprovalDecisionMetric("system", "expired")
				s.finishApprovalWaiting(ctx, &latest, "expired", false, "expired", map[string]any{"decision": "expired", "message": "审批已过期"})
				return latest, nil
			}
			return zero, err
		}
	} else if c.Approval.State == "approved" && c.Attempt.State == "ready" && state == "invalidated" {
		if err := s.store.InvalidateApprovedAction(ctx, c.Approval.ID, c.Intent.ID, d.Reason, now); err != nil {
			if latest, readErr := load(); readErr == nil && latest.Approval.State == "invalidated" {
				s.recordApprovalDecisionMetric("system", "invalidated")
				s.finishApprovalWaiting(ctx, &latest, "invalidated", false, "invalidated", map[string]any{"decision": "invalidated", "message": kernel.FirstNonEmpty(d.Reason, "审批已失效")})
				return latest, nil
			}
			return zero, err
		}
	}
	actor := source
	if strings.TrimSpace(c.Approval.Source) != "" {
		actor = c.Approval.Source
	}
	if state != "approved" {
		s.recordApprovalDecisionMetric(actor, state)
		if latest, e := load(); e == nil {
			reason := latest.Approval.Reason
			if reason == "" {
				reason = "审批未批准：" + state
			}
			s.finishApprovalWaiting(ctx, &latest, state, false, state, map[string]any{"decision": state, "message": reason})
			return latest, nil
		}
		return load()
	}
	// 审批后续跑 single-flight：持久领取租约，只有赢家继续执行/读取真实回执；defer 保证媒体与画布所有分支均释放续跑租约。
	followupEpoch, claimed, claimErr := s.store.ClaimActionFollowup(ctx, i.ID, s.cfg.InstanceID, now, s.cfg.LeaseTTL)
	if claimErr != nil {
		return zero, claimErr
	}
	if !claimed {
		return load()
	}
	defer func() {
		_ = s.store.ReleaseActionFollowup(ctx, i.ID, followupEpoch, time.Now().UTC())
	}()
	s.recordApprovalDecisionMetric(actor, "approved")
	if i.Stage == "media" {
		if i.Tool == "generate_media_batch" {
			if s.mediaBatch == nil {
				return zero, kernel.NewAppError(503, "批量媒体服务未就绪")
			}
			batch, found, getErr := s.store.GetMediaBatchByApproval(ctx, c.Approval.ID)
			if getErr != nil || !found || batch == nil {
				return zero, kernel.NotFound("批量媒体记录不存在")
			}
			if _, actErr := s.activateMediaBatch(ctx, batch.ID); actErr != nil {
				return zero, actErr
			}
			// 先 ClaimAction（ready → claimed）再 FinishAction（claimed → running），确保状态机合法推进且不静默失败。
			if claimedBatchAttempt, claimErr := s.store.ClaimAction(ctx, c, time.Now().UTC()); claimErr != nil {
				return zero, claimErr
			} else if claimedBatchAttempt {
				if finErr := s.store.FinishAction(ctx, c.Attempt.ID, dto.AttemptStateRunning, `{"batchId":"`+batch.ID+`","inProgress":true}`); finErr != nil {
					s.logger.Warn("mark batch approval attempt running failed", "batch_id", batch.ID, "attempt_id", c.Attempt.ID, "err", finErr)
				}
			}
			if promErr := s.promoteApprovalToMediaWait(ctx, c, dto.WaitingCallKindMediaBatch, "", batch.ID, 6*time.Hour); promErr != nil {
				s.logger.Warn("promote batch waiting failed", "batch_id", batch.ID, "err", promErr)
			}
			s.mediaBatch.Runner().Start(batch.ID)
			return load()
		}
		if e := s.paymentSvc.Execute(ctx, c, payCmd, p.Revision); e != nil {
			if latest, readErr := load(); readErr == nil {
				if latest.Attempt.State == "ready" {
					// 建单事务回滚后授权未消费：收敛为失效，避免恢复 worker 反复重放同一失败授权。
					s.invalidateFailedApprovedAction(ctx, latest, e.Error())
					return zero, e
				}
				if latest.Attempt.State != "ready" && latest.Attempt.State != dto.AttemptStateRunning {
					executed, outcome, delivery := waiting.DeliveryApprovalOutcome(&latest)
					delivery["message"] = kernel.FirstNonEmpty(e.Error(), stringValue(delivery["message"]))
					delivery["errorClass"] = dto.ErrorClassUnknown
					s.finishApprovalWaiting(ctx, &latest, "approved", executed, outcome, delivery)
				}
			}
			return zero, e
		}
		latest, e := load()
		if e == nil {
			if latest.Attempt.State == dto.AttemptStateRunning && latest.Intent.Runtime == "api" {
				// API Run 异步媒体已提交在途：晋升 waiting_call 为 kind="media" 并切入 waiting_media，由零轮询观察池等待终态后再唤醒 Pi。
				var receiptMap map[string]any
				_ = json.Unmarshal([]byte(latest.Attempt.Receipt), &receiptMap)
				taskID := stringValue(receiptMap["taskId"])
				if promErr := s.promoteApprovalToMediaWait(ctx, latest, dto.WaitingCallKindMedia, taskID, "", 60*time.Minute); promErr != nil {
					s.logger.Warn("promote media waiting failed", "approval_id", latest.Approval.ID, "task_id", taskID, "err", promErr)
				}
				return latest, nil
			}
			executed, outcome, delivery := waiting.DeliveryApprovalOutcome(&latest)
			s.finishApprovalWaiting(ctx, &latest, "approved", executed, outcome, delivery)
		}
		return latest, e
	}
	if i.Stage != "canvas" {
		return zero, kernel.BadRequest("动作类型不支持")
	}
	if json.Unmarshal([]byte(i.Command), &command) != nil || len(command.Operations) == 0 {
		return zero, kernel.BadRequest("操作损坏")
	}
	claimedAttempt, e := s.store.ClaimAction(ctx, c, time.Now().UTC())
	if e != nil {
		return zero, e
	}
	if !claimedAttempt {
		return load()
	}
	snapRes, applyErr := s.ports.Workspace.Canvas.ApplyOperationsWithSnapshot(ctx, user, i.ProjectID, i.ActionKey, p.Revision, command.Operations)
	status := "completed"
	var raw []byte
	var result map[string]any
	var undoReceipt *dto.CanvasUndoReceipt
	if applyErr != nil {
		status = "unconfirmed"
		raw = []byte(`{"message":"画布提交结果待核对"}`)
		result = map[string]any{"message": "画布提交结果待核对", "state": status}
	} else {
		result = cloneObjectMap(command.Result)
		projectTitle := ""
		if command.RenameTo != "" {
			if renameErr := s.ports.Workspace.Canvas.RenameProject(ctx, user, i.ProjectID, command.RenameTo); renameErr == nil {
				projectTitle = command.RenameTo
				result["projectTitle"] = command.RenameTo
				// 标题属于语义字段，重命名成功后重算最新快照哈希以保证撤销 CAS 哈希准确命中。
				if fresh, freshErr := s.ports.Workspace.Canvas.GetProject(ctx, user, i.ProjectID); freshErr == nil {
					if h := snapshotHashOfProject(fresh); canvascap.IsValidSnapshotHash(h) {
						snapRes.AfterSnapshotHash = h
					}
					if fresh.Revision > snapRes.Revision {
						snapRes.Revision = fresh.Revision
					}
				}
			}
		}
		result["revision"] = snapRes.Revision
		result["mutationId"] = snapRes.MutationID
		if rec, mutErr := s.recordCanvasMutation(ctx, i, snapRes, result); mutErr != nil {
			s.logger.Warn("record agent canvas mutation failed", "run_id", i.RunID, "step_id", i.CallID, "err", mutErr)
		} else if rec != nil {
			undoReceipt = rec
			result["undo"] = rec
			result["undoStatus"] = agentmodel.CanvasMutationStatusApplied
		}
		attemptReceipt := canvasAttemptReceipt{
			Revision:     snapRes.Revision,
			MutationID:   snapRes.MutationID,
			ProjectTitle: projectTitle,
			Undo:         undoReceipt,
		}
		if undoReceipt != nil {
			attemptReceipt.UndoStatus = agentmodel.CanvasMutationStatusApplied
		}
		raw, _ = json.Marshal(attemptReceipt)
	}
	// 画布由自身事务提交；尝试回执与业务结果先独立持久化，再经统一工具终态写入器投影一次。
	if err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		return tx.FinishAction(ctx, c.Attempt.ID, status, string(raw))
	}); err != nil {
		return zero, err
	}
	s.invalidateReadCache(i.RunID)
	latestCard, loadErr := load()
	if loadErr != nil {
		return zero, loadErr
	}
	if status != "completed" {
		// 结果未知：保持等待与工具 pending 待核对，恢复观察用原动作键补写，不新建第二次动作。
		_ = s.updateToolPendingReview(ctx, i.RunID, "", 0, i.CallID, latestCard.Approval.ID, i.Tool,
			pendingToolResult(dto.ToolPendingNeedsReview, "画布提交结果待核对", map[string]any{
				"waitingCallId": kernel.FirstNonEmpty(waitingIDForCard(ctx, s, latestCard), ""), "approvalId": latestCard.Approval.ID,
				"requiredAction": dto.RequiredActionReview, "code": dto.ToolPendingNeedsReview,
			}), now)
		return latestCard, nil
	}
	latestCard.Attempt.State = status
	latestCard.Attempt.Receipt = string(raw)
	s.finishApprovalWaiting(ctx, &latestCard, "approved", true, "completed", result)
	_ = s.emitCanvasChangedEvent(ctx, i.RunID, "", 0, dto.CanvasChangedPayload{
		ProjectID: i.ProjectID, Revision: snapRes.Revision, BaseRevision: p.Revision, MutationID: snapRes.MutationID,
		Source: "agent", NodeIDs: anyStringList(result["nodeIds"]), Operations: command.Operations, Undo: undoReceipt,
	})
	return load()
}

// waitingIDForCard 仅用于待核对结果关联；读取当前等待表按审批 ID 精确匹配。
func waitingIDForCard(ctx context.Context, s *Service, card dto.ActionCard) string {
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
	}
	if card.Intent.Runtime == "api" {
		run, found, err := s.store.GetRun(ctx, card.Intent.RunID)
		if err == nil && found && run != nil && run.WaitingCallID != "" {
			return run.WaitingCallID
		}
	}
	if waiting, found, err := s.store.GetWaitingCallByApproval(ctx, card.Approval.ID); err == nil && found && waiting != nil {
		return waiting.ID
	}
	return ""
}

// stageCanvas 冻结预览并（在需要审批时）登记待审批动作与等待调用；严格使用不可变 RunLeaseFence 过 CAS。
func (s *Service) stageCanvas(ctx context.Context, fence dto.RunLeaseFence, run *dto.AgentRun, callID, name string, policy int64, revision int64, ops []map[string]any, result map[string]any, permissionVersion int64, batchTools []string) (dto.ActionCard, *agentmodel.WaitingCall, bool, error) {
	if !fence.Valid() {
		return dto.ActionCard{}, nil, false, ErrStaleLease
	}
	if service.IsMediaTool(name) {
		result["submitted"] = false
	}
	renameTo := stringValue(result["renameTo"])
	delete(result, "renameTo")
	raw, err := json.Marshal(frozenCanvas{
		Operations: ops, Result: result, BatchTools: batchTools, RenameTo: renameTo,
		LeaseOwner: fence.LeaseOwner, LeaseEpoch: fence.LeaseEpoch,
	})
	if err != nil {
		return dto.ActionCard{}, nil, false, err
	}
	now := time.Now().UTC()
	c, err := s.freezeStep(ctx, dto.ActionIntent{UserID: run.UserID, ProjectID: run.ProjectID, ConversationID: run.ConversationID, Runtime: "api", PermissionVersion: permissionVersion, RunID: run.ID, CallID: callID, Tool: name, Stage: "canvas", Version: 1, Revision: revision, PolicyRevision: policy, Command: string(raw)}, now)
	if err != nil {
		return c, nil, false, err
	}
	permission, err := s.store.Permission(ctx, run.UserID, run.ProjectID, run.ConversationID)
	if err != nil {
		return dto.ActionCard{}, nil, false, err
	}
	waitApproval := canvasWriteRequiresApproval(permission.Mode, name)
	var waiting *agentmodel.WaitingCall
	_, err = s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, dbRun *dto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		state, parseErr := parseRunState(dbRun.StateJSON)
		if parseErr != nil {
			return nil, parseErr
		}
		if err := tx.StageAction(ctx, &c); err != nil {
			return nil, err
		}
		if waitApproval {
			updates, registered, waitErr := s.stageApprovalWaiting(ctx, tx, dbRun, state, emit, &c, now)
			if waitErr != nil {
				return nil, waitErr
			}
			waiting = registered
			if updates == nil {
				updates = map[string]any{}
			}
			return updates, nil
		}
		return map[string]any{}, nil
	})
	if err != nil {
		return dto.ActionCard{}, nil, waitApproval, err
	}
	return c, waiting, waitApproval, nil
}
