package payment

import (
	"context"
	"encoding/json"
	"errors"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
)

// AttemptStateForResult 根据真实提交回执推导 ExecutionAttempt 状态：
//   - inProgress == true && taskId != "" 精确映射为 dto.AttemptStateRunning，明确区分“已建单在途”与“提交边界未知”；
//   - inProgress == true 但无 taskId 保持 unconfirmed；
//   - ok == true 映射为 completed；
//   - generation_failed / cancelled 映射为 failed；
//   - ownership_changed / node_removed 按 upstreamStatus 收敛，避免节点失效后永久锁死同节点手动重试。
func AttemptStateForResult(result map[string]any) string {
	stillRunning, _ := result["inProgress"].(bool)
	taskID := stringValue(result["taskId"])
	code := stringValue(result["code"])
	upstreamStatus := stringValue(result["upstreamStatus"])
	switch {
	case stillRunning && taskID != "":
		return agentdto.AttemptStateRunning
	case stillRunning:
		return agentdto.AttemptStateUnconfirmed
	case result["ok"] == true:
		return agentdto.AttemptStateCompleted
	case code == "generation_failed" || code == "cancelled":
		return agentdto.AttemptStateFailed
	case code == "ownership_changed" || code == "node_removed":
		switch upstreamStatus {
		case "succeeded":
			return agentdto.AttemptStateCompleted
		case "failed", "cancelled":
			return agentdto.AttemptStateFailed
		}
	}
	return agentdto.AttemptStateUnconfirmed
}

// Execute 是已批准单笔媒体生成的唯一副作用入口：
// 建单与画布节点占用在同一数据库工作单元内原子生效，预检、上游提交与终态回写均在事务外执行。
func (s *Service) Execute(ctx context.Context, card agentdto.ActionCard, cmd Command, baseRevision int64) error {
	if s.executor == nil {
		return kernel.NewAppError(503, "媒体执行器尚未就绪")
	}
	intent := card.Intent
	canvasUnit, ok := s.canvas.(agentdto.CanvasUnitPort)
	if !ok {
		return errors.New("画布不支持事务占用")
	}
	cmd.Request.Price = &cmd.Price
	cmd.Request.AfterCommit = func() { canvasUnit.NotifyCommitted(ctx, intent.UserID, intent.ProjectID) }
	cmd.Request.Consume = func(unit any) error {
		if err := s.store.ConsumePayment(ctx, unit, card); err != nil {
			return err
		}
		return canvasUnit.ApplyInUnit(ctx, unit, intent.UserID, intent.ProjectID, intent.ActionKey, baseRevision, cmd.Operations)
	}
	result, err := s.executor.SubmitApproved(ctx, intent, cmd.Request)
	if err != nil {
		return s.store.FinishAction(ctx, card.Attempt.ID, agentdto.AttemptStateUnconfirmed, `{"message":"提交状态待核对"}`)
	}
	rows, readErr := s.store.ActionCards(ctx, intent.UserID, intent.ProjectID, intent.ConversationID, card.Approval.ID)
	if readErr != nil {
		return readErr
	}
	if len(rows) != 1 {
		return errors.New("审批已失效")
	}
	if rows[0].Attempt.State == agentdto.AttemptStateReady {
		if result != nil && result["submitted"] == false && stringValue(result["message"]) != "" {
			code := stringValue(result["code"])
			if code == string(kernel.ReasonAgentBudgetExceeded) || code == string(kernel.ReasonInsufficientPoolCredits) || code == "account_disabled" {
				return kernel.NewBusinessError(kernel.ErrorReason(code), stringValue(result["message"]))
			}
			return kernel.BadRequest("建单事务未提交，节点和预占已回滚：" + stringValue(result["message"]))
		}
		return kernel.BadRequest("建单事务未提交，节点和预占已回滚，请刷新确认")
	}
	if rows[0].Attempt.State == agentdto.AttemptStateCompleted {
		return nil
	}
	if rows[0].Attempt.State == agentdto.AttemptStateClaimed && stringValue(result["code"]) == "generation_uncertain" && stringValue(result["taskId"]) == "" {
		return kernel.NewBusinessError("idempotency_key_conflict", "该授权已被其他执行者消费")
	}
	if s.hooks.OnMediaMutationNotUndoable != nil {
		s.hooks.OnMediaMutationNotUndoable(ctx, intent)
	}
	return s.PersistDelivery(ctx, card, result, cmd)
}

// PersistDelivery 持久化真实业务尝试回执并通过窄接口 IncrementRunMediaCountTx 原子累加本轮媒体计数。
func (s *Service) PersistDelivery(ctx context.Context, card agentdto.ActionCard, result map[string]any, cmd Command) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	state := AttemptStateForResult(result)
	err = s.store.Transaction(ctx, func(tx Store) error {
		if err := tx.MarkObserved(ctx, card.Attempt.ID, state, string(raw)); err != nil {
			return err
		}
		if card.Intent.Runtime == "api" && result["submitted"] == true {
			deltaSecs := 0
			if card.Intent.Tool == "generate_video" {
				deltaSecs = deliverySeconds(result, cmd)
			}
			if err := tx.IncrementRunMediaCountTx(ctx, card.Intent.RunID, 1, deltaSecs); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil && s.hooks.OnRefreshCheckpoint != nil {
		s.hooks.OnRefreshCheckpoint(ctx, card.Intent.UserID, card.Intent.ProjectID, card.Intent.ConversationID)
	}
	return err
}

func deliverySeconds(result map[string]any, cmd Command) int {
	for _, value := range []any{result["seconds"], cmd.Authorization.VideoSeconds, cmd.Request.VideoSeconds} {
		switch typed := value.(type) {
		case float64:
			if typed > 0 {
				return int(typed)
			}
		case int:
			if typed > 0 {
				return typed
			}
		case int64:
			if typed > 0 {
				return int(typed)
			}
		}
	}
	return 0
}
