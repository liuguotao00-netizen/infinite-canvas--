package application

import (
	"context"
	"strings"
	"time"

	"mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/agentbudget"
)

const (
	stopCodeAgentBudget      = "agent_budget_exceeded"
	stopCodeGenerationBudget = "generation_budget_exceeded"
	stopCodeVideoSeconds     = "video_seconds_budget_exceeded"
)

func isBudgetStopCode(code string) bool {
	switch strings.TrimSpace(code) {
	case stopCodeAgentBudget, stopCodeGenerationBudget, stopCodeVideoSeconds:
		return true
	default:
		return false
	}
}

// runBudgetStop 判断持久化 Run 的积分上限（必填正数）与可选任务数/视频秒数上限（0 表示不限制）
// 是否已经耗尽（含先前工具已记录的停止码）。
func (s *Service) runBudgetStop(ctx context.Context, run *dto.AgentRun, state *runState) (string, string) {
	if state != nil && isBudgetStopCode(state.BudgetStoppedCode) {
		return state.BudgetStoppedCode, kernel.FirstNonEmpty(state.BudgetStoppedMessage, "本轮预算已耗尽")
	}
	if run == nil {
		return "", ""
	}
	usedTasks := 0
	usedSeconds := 0
	if state != nil {
		usedTasks = state.GeneratedMediaTasks
		usedSeconds = state.GeneratedVideoSecs
	}
	heldMicro := int64(0)
	usageVerified := false
	if s.paymentSvc != nil {
		if usage, ok := s.paymentSvc.VerifiedTurnUsage(ctx, run.UserID, run.AgentTurnID); ok {
			usageVerified = true
			heldMicro = usage.HeldCreditsMicrocredits
			if usage.MediaTasks > usedTasks {
				usedTasks = usage.MediaTasks
			}
			if usage.VideoSeconds > usedSeconds {
				usedSeconds = usage.VideoSeconds
			}
		}
	}
	if run.MaxCredits > 0 && usageVerified {
		if maxMicro, err := agentbudget.CreditsToMicrocredits(run.MaxCredits); err == nil && maxMicro > 0 && heldMicro >= maxMicro {
			return stopCodeAgentBudget, "本轮 Agent 积分预算已用尽"
		}
	}
	if run.MaxGenerationTasks > 0 && usedTasks >= run.MaxGenerationTasks {
		return stopCodeGenerationBudget, "本轮最多提交的生成任务数已达上限"
	}
	if run.MaxVideoSeconds > 0 && usedSeconds >= run.MaxVideoSeconds {
		return stopCodeVideoSeconds, "本轮视频生成累计秒数已达上限"
	}
	return "", ""
}

// markRunBudgetStopped 使用不可变租约围栏把停止码持久化到 Run 状态，并在同一 fenced 事务内使该 Run
// 尚未决定的 pending 媒体审批失效、关闭未执行尝试；提交后再通知等待表，避免无 fence 越权写入或事务外竞态。
func (s *Service) markRunBudgetStopped(ctx context.Context, fence dto.RunLeaseFence, code, message string) error {
	if !fence.Valid() {
		return ErrStaleLease
	}
	if !isBudgetStopCode(code) {
		return nil
	}
	message = kernel.FirstNonEmpty(strings.TrimSpace(message), "本轮预算已耗尽")
	now := time.Now().UTC()
	var invalidatedCards []dto.ActionCard
	_, err := s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, row *dto.AgentRun, _ func(string, any) error) (map[string]any, error) {
		state, parseErr := parseRunState(row.StateJSON)
		if parseErr != nil {
			return nil, parseErr
		}
		if state.BudgetStoppedCode == "" {
			state.BudgetStoppedCode = code
			state.BudgetStoppedMessage = message
		}
		// 在同一 fenced 事务内把该 Run 尚未决定的 pending 媒体审批置失效并关闭等待尝试。
		cards, readErr := tx.ActionCards(ctx, row.UserID, row.ProjectID, row.ConversationID, "")
		if readErr != nil {
			return nil, readErr
		}
		for _, card := range cards {
			if card.Intent.RunID != fence.RunID || card.Intent.Stage != "media" || card.Approval.State != "pending" {
				continue
			}
			changed, invErr := tx.InvalidatePendingApprovalTx(ctx, card.Approval.ID, card.Intent.ID, message, now)
			if invErr != nil {
				return nil, invErr
			}
			if changed {
				card.Approval.State = "invalidated"
				card.Approval.Reason = message
				card.Attempt.State = "closed"
				invalidatedCards = append(invalidatedCards, card)
			}
		}
		return map[string]any{"state_json": encodeRunState(state)}, nil
	})
	if err != nil {
		return err
	}
	for i := range invalidatedCards {
		card := invalidatedCards[i]
		s.finishApprovalWaiting(ctx, &card, "invalidated", false, "invalidated", map[string]any{
			"decision": "invalidated", "code": code, "message": message,
		})
	}
	return nil
}
