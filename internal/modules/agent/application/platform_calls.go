package application

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"mfncanvas/internal/modules/agent/application/mediabatch"
	"mfncanvas/internal/modules/agent/application/payment"
	"mfncanvas/internal/modules/agent/application/toolgate"
	"mfncanvas/internal/modules/agent/application/tools"
	"mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/modules/agent/toolcatalog"
	"mfncanvas/internal/platform/kernel"
)

// StagePlatformCall 接收平台写入提案；仅当服务端内部网关置位 TrustedDirectChannel 且当前画布无显式只读锁时允许直通执行。
func (s *Service) StagePlatformCall(ctx context.Context, user string, d dto.PlatformCall) (dto.ActionCard, error) {
	var zero dto.ActionCard
	if user == "" || d.Execution == "" || d.CallID == "" || len(d.CallID) > 180 || d.ProjectID == "" || d.ConversationID == "" || !service.IsWriteTool(d.Name) ||
		math.IsNaN(d.Budget) || math.IsInf(d.Budget, 0) || d.Budget < 0 || d.MaxGenerationTasks < 0 || d.MaxVideoSeconds < 0 {
		return zero, kernel.BadRequest("无效平台请求")
	}
	if _, normalizeErr := service.NormalizeMaxSteps(d.MaxSteps); normalizeErr != nil {
		return zero, kernel.BadRequest(normalizeErr.Error())
	}
	if err := s.requireActiveAccount(ctx, user); err != nil {
		return zero, err
	}
	toolPol, known := toolcatalog.PolicyFor(d.Name)
	if !known {
		return zero, kernel.BadRequest("未知工具")
	}
	if !containsString(toolPol.Environments, "external") {
		return zero, kernel.BadRequest("该工具不支持外部平台调用")
	}
	if err := tools.ValidateArguments(d.Name, d.Args); err != nil {
		return zero, kernel.BadRequest(err.Error())
	}
	run := platformRunKey(user, d.ProjectID, d.ConversationID, d.Execution)
	snap, e := s.ports.Workspace.Canvas.GetProject(ctx, user, d.ProjectID)
	if e != nil {
		return zero, e
	}
	if snap.ID != d.ProjectID {
		return zero, kernel.BadRequest("项目归属不匹配")
	}
	policy, e := s.loadToolPolicy(ctx, run, user, "tool")
	if e != nil {
		return zero, e
	}
	for _, disabled := range policy.DisabledTools {
		if disabled == d.Name {
			return zero, kernel.BadRequest("管理员已禁用此工具")
		}
	}
	permission, explicitlySaved, e := s.store.PermissionWithExplicit(ctx, user, d.ProjectID, d.ConversationID)
	if e != nil {
		return zero, e
	}
	if permission.Mode == "read_only" {
		return zero, kernel.BadRequest("当前会话只读")
	}
	directChannel := d.TrustedDirectChannel && !explicitlySaved
	if directChannel {
		hasReadOnly, roErr := s.store.HasExplicitReadOnlyPermission(ctx, user, d.ProjectID)
		if roErr != nil {
			return zero, roErr
		}
		if hasReadOnly {
			return zero, kernel.BadRequest("当前画布存在只读保护会话，禁止外部通道写入")
		}
	}
	budgetConvID := d.ConversationID
	if directChannel {
		budgetConvID = dto.ExternalDirectBudgetConversationID
	}
	budgetScopeKey := dto.ExternalTurnBudgetScopeKey(user, d.ProjectID, budgetConvID)
	cards, e := s.store.ActionCards(ctx, user, d.ProjectID, d.ConversationID, "")
	if e != nil {
		return zero, e
	}
	fingerprint, _ := json.Marshal(d)
	callKey := fmt.Sprintf("%x", sha256.Sum256(fingerprint))
	for _, card := range cards {
		if card.Intent.Runtime != "external" || card.Intent.RunID != run {
			continue
		}
		if card.Intent.CallID == d.CallID {
			if card.Intent.InputHash != callKey {
				return zero, kernel.NewBusinessError("idempotency_key_conflict", "同键参数变化")
			}
			return card, nil
		}
		if card.Approval.State == "pending" && card.Approval.ExpiresAt.After(time.Now()) {
			return zero, kernel.BadRequest("approval_deferred")
		}
	}
	disabledSet := toolgate.DisabledSet(policy)
	var batchTools []string
	if d.Name == "apply_canvas_batch" {
		if rej := toolgate.CheckBatchChildren(d.Args, disabledSet); rej != nil {
			return zero, kernel.Forbidden(rej.Message)
		}
		batchTools = toolgate.ExtractBatchChildTools(d.Args)
		for _, childTool := range batchTools {
			childPol, childKnown := toolcatalog.PolicyFor(childTool)
			if !childKnown || !containsString(childPol.Environments, "external") {
				return zero, kernel.BadRequest("批量画布操作包含不支持外部平台调用的子工具：" + childTool)
			}
			if e := s.checkWorkDependencies(ctx, user, d.ProjectID, d.ConversationID, childTool, ""); e != nil {
				return zero, e
			}
		}
	}
	if e := s.checkWorkDependencies(ctx, user, d.ProjectID, d.ConversationID, d.Name, stringValue(d.Args["nodeId"])); e != nil {
		return zero, e
	}
	i := dto.ActionIntent{UserID: user, ProjectID: d.ProjectID, ConversationID: d.ConversationID, Runtime: "external", RunID: run, CallID: d.CallID, Tool: d.Name, Version: 1, Revision: snap.Revision, PolicyRevision: policy.Revision, InputHash: callKey, PermissionVersion: permission.Version}
	// 外部批量媒体生成（generate_media_batch）：强制无金丝雀（Canary=false）、无内部 Pi Run（RunID=""）；
	// 统一经 paymentSvc.ResolveTurn 接入外部会话 TurnBudget + TurnUsage 累计账本，与单媒共享同一硬预算上限。
	if d.Name == "generate_media_batch" {
		if s.mediaBatch == nil {
			return zero, kernel.NewAppError(503, "批量媒体服务未就绪")
		}
		if delErr := s.store.EnsureConversationNotDeleted(ctx, user, d.ProjectID, d.ConversationID); delErr != nil {
			if errors.Is(delErr, repository.ErrConversationDeleted) {
				return zero, conversationDeletedError()
			}
			return zero, delErr
		}
		turn, turnErr := s.paymentSvc.ResolveTurn(ctx, i, payment.MediaProposal{
			Requested:            d.Budget,
			MaxGenerationTasks:   d.MaxGenerationTasks,
			MaxVideoSeconds:      d.MaxVideoSeconds,
			ExternalDirectAuto:   directChannel,
			BudgetConversationID: budgetConvID,
		}, permission, nil)
		if turnErr != nil {
			var budgetErr *payment.BudgetError
			if errors.As(turnErr, &budgetErr) {
				return zero, kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, budgetErr.Message)
			}
			return zero, turnErr
		}
		extPrepared, prepErr := s.mediaBatch.PrepareExternalDirectBatch(ctx, s.ports.Media.Catalog, mediabatch.ExternalDirectBatchInput{
			UserID:                  user,
			ProjectID:               d.ProjectID,
			ConversationID:          budgetConvID,
			CallID:                  d.CallID,
			Args:                    d.Args,
			Selection:               d.Selection,
			AgentTurnID:             turn.TurnID,
			MaxCreditsMicrocredits:  turn.MaxCreditsMicrocredits,
			UsedCreditsMicrocredits: turn.HeldCreditsMicrocredits,
			MaxGenerationTasks:      turn.MaxGenerationTasks,
			UsedGenerationTasks:     turn.UsedTasks,
			MaxVideoSeconds:         turn.MaxVideoSeconds,
			UsedVideoSeconds:        turn.UsedVideoSecs,
		})
		if prepErr != nil {
			return zero, prepErr
		}
		prepared := extPrepared.Prepared
		effectivePerm := permission
		if directChannel {
			effectivePerm.Mode = "auto"
		}
		multiplier := 1 + prepared.Batch.MaxRetries
		authDecision, authErr := payment.EvaluateBatchAuthorization(
			effectivePerm,
			turn,
			prepared.CapMicrocredits,
			prepared.Batch.TotalItems*multiplier,
			prepared.TotalVideoSecs*multiplier,
		)
		if authErr != nil {
			return zero, kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, authErr.Error())
		}
		if directChannel && !authDecision.AutoExecute {
			return zero, kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮外部直通批量生成超出累计安全预算上限")
		}
		now := time.Now().UTC()
		summary := fmt.Sprintf("批量生成 %d 项 %s（并发 %d，总额封顶 %.4f 积分）", prepared.Batch.TotalItems, prepared.Batch.Mode, prepared.Batch.Concurrency, float64(prepared.CapMicrocredits)/1_000_000)
		i.Stage = "media"
		i.Command = buildMediaBatchCommandJSON(prepared.Batch, prepared.Items, extPrepared.Selection, extPrepared.CleanOpts, prepared.CapMicrocredits, summary)
		card, freezeErr := s.freezeStep(ctx, i, now)
		if freezeErr != nil {
			return zero, freezeErr
		}
		card.Approval.ID = extPrepared.ApprovalID
		card.Approval.ExpiresAt = now.Add(30 * time.Minute)
		card.Attempt.UpdatedAt = now
		if authDecision.AutoExecute {
			if _, actErr := s.activateMediaBatch(ctx, prepared.Batch.ID); actErr != nil {
				cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				_, _ = s.store.UpdateMediaBatchCAS(cleanupCtx, prepared.Batch.ID, prepared.Batch.Revision, map[string]any{
					"phase":      dto.MediaBatchPhaseDone,
					"updated_at": time.Now().UTC(),
				})
				cleanupCancel()
				return zero, actErr
			}
			nodeIDs := mediabatch.CollectBatchNodeIDs(prepared.Items)
			groupNodeID := mediabatch.ResolveBatchGroupNodeID(ctx, s.ports.Workspace.Canvas, user, d.ProjectID, prepared.Batch.ID)
			receiptRaw, _ := json.Marshal(map[string]any{
				"ok":          true,
				"submitted":   true,
				"batchId":     prepared.Batch.ID,
				"groupNodeId": groupNodeID,
				"nodeIds":     nodeIDs,
				"total":       prepared.Batch.TotalItems,
				"capCredits":  float64(prepared.CapMicrocredits) / 1_000_000,
			})
			decidedAt := time.Now().UTC()
			card.Approval.State = "approved"
			card.Approval.Actor = user
			card.Approval.Source = payment.AuthorizationAuto
			card.Approval.DecisionKey = "ext-batch-" + card.Approval.ID
			card.Approval.DecidedAt = &decidedAt
			card.Attempt.State = dto.AttemptStateCompleted
			card.Attempt.Receipt = string(receiptRaw)
			card.Attempt.UpdatedAt = decidedAt
			if stageErr := s.store.Transaction(ctx, func(tx *repository.Store) error {
				if _, _, lockErr := tx.GetTurnBudgetForUpdate(ctx, budgetScopeKey); lockErr != nil {
					return lockErr
				}
				return tx.StageAction(ctx, &card)
			}); stageErr != nil {
				if errors.Is(stageErr, repository.ErrConversationDeleted) {
					return zero, conversationDeletedError()
				}
				return zero, stageErr
			}
			s.mediaBatch.Runner().Start(prepared.Batch.ID)
			return card, nil
		}
		if stageErr := s.store.Transaction(ctx, func(tx *repository.Store) error {
			if _, _, lockErr := tx.GetTurnBudgetForUpdate(ctx, budgetScopeKey); lockErr != nil {
				return lockErr
			}
			if err := tx.StageAction(ctx, &card); err != nil {
				return err
			}
			return stageApprovalWaitingCodex(ctx, tx, &card, now)
		}); stageErr != nil {
			if errors.Is(stageErr, repository.ErrConversationDeleted) {
				return zero, conversationDeletedError()
			}
			return zero, stageErr
		}
		return card, nil
	}
	var proposal *payment.MediaProposal
	var card dto.ActionCard
	var decision payment.AuthorizationDecision
	if service.IsMediaTool(d.Name) {
		proposal = &payment.MediaProposal{
			Args: d.Args, Selection: d.Selection, Turn: "external-" + run[:48],
			Requested: d.Budget, MaxGenerationTasks: d.MaxGenerationTasks, MaxVideoSeconds: d.MaxVideoSeconds,
			ExternalDirectAuto: directChannel, BudgetConversationID: budgetConvID,
		}
	}
	if proposal != nil {
		// 建节点与报价合并为单张媒体审批卡；是否自动执行只由服务端唯一授权决策决定。
		card, decision, e = s.paymentSvc.Prepare(ctx, i, *proposal, nil)
		if e != nil {
			var budgetErr *payment.BudgetError
			if errors.As(e, &budgetErr) {
				return zero, kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, budgetErr.Message)
			}
			var preflightErr *payment.PreflightError
			if errors.As(e, &preflightErr) {
				return zero, kernel.BadRequest(kernel.FirstNonEmpty(stringValue(preflightErr.Result["message"]), "媒体预检未通过"))
			}
		}
	} else {
		ec := &tools.ExecContext{
			Ctx: ctx, UserID: user, RunID: run, ProjectID: d.ProjectID, ConversationID: d.ConversationID,
			CallID: d.CallID, Selection: d.Selection, DisabledTools: disabledSet,
		}
		ec.Preview = func(revision int64, ops []map[string]any, result map[string]any, effects tools.ToolSideEffects) error {
			if revision != snap.Revision {
				return kernel.BadRequest("画布已变化")
			}
			if service.IsMediaTool(d.Name) {
				result["submitted"] = false
			}
			data, err := json.Marshal(frozenCanvas{
				Operations: ops, Result: result, BatchTools: batchTools,
				RenameTo:       strings.TrimSpace(effects.RenameConversationTo),
				AnchorCardSync: effects.AnchorCardSync,
			})
			if err != nil {
				return err
			}
			i.Command = string(data)
			i.Stage = "canvas"
			card, err = s.freezeStep(ctx, i, time.Now().UTC())
			return err
		}
		result, _, err := s.registry.Execute(ec, d.Name, d.Args)
		if err != nil {
			return zero, err
		}
		if card.Intent.ID == "" {
			return zero, kernel.BadRequest("未生成新操作：" + stringValue(result["message"]))
		}
	}
	if e != nil {
		return zero, e
	}
	autoMediaNow := e == nil && card.Intent.Stage == "media" && decision.AutoExecute
	autoCanvasNow := e == nil && card.Intent.Stage == "canvas" && (directChannel || !canvasWriteRequiresApproval(permission.Mode, d.Name))
	waitApproval := (e == nil && card.Intent.Stage == "media" && !autoMediaNow) || (e == nil && card.Intent.Stage == "canvas" && !autoCanvasNow)
	now := time.Now().UTC()
	e = s.store.Transaction(ctx, func(tx *repository.Store) error {
		// 外部媒体提案按会话预算记录串行化：并发首次提案与待审批裁决只有一个进入可执行状态。
		if card.Intent.Runtime == "external" && card.Intent.Stage == "media" {
			if _, _, lockErr := tx.GetTurnBudgetForUpdate(ctx, budgetScopeKey); lockErr != nil {
				return lockErr
			}
			existingCards, readErr := tx.ActionCards(ctx, user, d.ProjectID, d.ConversationID, "")
			if readErr != nil {
				return readErr
			}
			for _, existing := range existingCards {
				if existing.Intent.ID == card.Intent.ID {
					continue
				}
				if existing.Approval.State == "pending" && existing.Approval.ExpiresAt.After(now) {
					return kernel.BadRequest("approval_deferred")
				}
			}
		}
		if err := tx.StageAction(ctx, &card); err != nil {
			return err
		}
		if waitApproval {
			return stageApprovalWaitingCodex(ctx, tx, &card, now)
		}
		return nil
	})
	if e != nil {
		if errors.Is(e, repository.ErrConversationDeleted) {
			return zero, conversationDeletedError()
		}
		return zero, e
	}
	if autoMediaNow {
		return s.autoMedia(ctx, card)
	}
	if !waitApproval && card.Intent.Stage == "canvas" {
		return s.autoCanvas(ctx, card)
	}
	return card, nil
}
