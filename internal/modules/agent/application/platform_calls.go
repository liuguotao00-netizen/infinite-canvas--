package application

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"mfncanvas/internal/modules/agent/application/payment"
	"mfncanvas/internal/modules/agent/application/toolgate"
	"mfncanvas/internal/modules/agent/application/tools"
	"mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/modules/agent/toolcatalog"
	"mfncanvas/internal/platform/kernel"
)

// StagePlatformCall 只接收平台写入提案，不授予付款权限，也不启动 Pi。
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
	supportsExternal := false
	for _, env := range toolPol.Environments {
		if env == "external" {
			supportsExternal = true
			break
		}
	}
	if !supportsExternal {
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
	permission, e := s.store.Permission(ctx, user, d.ProjectID, d.ConversationID)
	if e != nil {
		return zero, e
	}
	if permission.Mode == "read_only" {
		return zero, kernel.BadRequest("当前会话只读")
	}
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
			if e := s.checkWorkDependencies(ctx, user, d.ProjectID, d.ConversationID, childTool, ""); e != nil {
				return zero, e
			}
		}
	}
	if e := s.checkWorkDependencies(ctx, user, d.ProjectID, d.ConversationID, d.Name, stringValue(d.Args["nodeId"])); e != nil {
		return zero, e
	}
	i := dto.ActionIntent{UserID: user, ProjectID: d.ProjectID, ConversationID: d.ConversationID, Runtime: "external", RunID: run, CallID: d.CallID, Tool: d.Name, Version: 1, Revision: snap.Revision, PolicyRevision: policy.Revision, InputHash: callKey, PermissionVersion: permission.Version}
	var proposal *payment.MediaProposal
	var card dto.ActionCard
	var decision payment.AuthorizationDecision
	if service.IsMediaTool(d.Name) {
		proposal = &payment.MediaProposal{
			Args: d.Args, Selection: d.Selection, Turn: "external-" + run[:48],
			Requested: d.Budget, MaxGenerationTasks: d.MaxGenerationTasks, MaxVideoSeconds: d.MaxVideoSeconds,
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
		ec.Preview = func(revision int64, ops []map[string]any, result map[string]any) error {
			if revision != snap.Revision {
				return kernel.BadRequest("画布已变化")
			}
			if service.IsMediaTool(d.Name) {
				result["submitted"] = false
			}
			renameTo := stringValue(result["renameTo"])
			delete(result, "renameTo")
			data, err := json.Marshal(frozenCanvas{Operations: ops, Result: result, BatchTools: batchTools, RenameTo: renameTo})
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
	waitApproval := (e == nil && card.Intent.Stage == "media" && !autoMediaNow) || (e == nil && card.Intent.Stage == "canvas" && canvasWriteRequiresApproval(permission.Mode, d.Name))
	now := time.Now().UTC()
	e = s.store.Transaction(ctx, func(tx *repository.Store) error {
		// 外部媒体提案按会话预算记录串行化：并发首次提案与待审批裁决只有一个进入可执行状态。
		if card.Intent.Runtime == "external" && card.Intent.Stage == "media" {
			if _, _, lockErr := tx.GetTurnBudgetForUpdate(ctx, dto.ExternalTurnBudgetScopeKey(user, d.ProjectID, d.ConversationID)); lockErr != nil {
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
			return s.stageApprovalWaitingCodex(ctx, tx, &card, now)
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
