package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/modules/agent/application/payment"
	"mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

var errDecisionInvalidated = errors.New("decision authorization invalidated")

// decisionInvalidatedError 携带明确中文失效原因，同时通过 Unwrap 保持 errors.Is(..., errDecisionInvalidated) 语义，
// 杜绝审批失效时写入空白 reason。
type decisionInvalidatedError struct {
	reason string
}

func (e decisionInvalidatedError) Error() string {
	if strings.TrimSpace(e.reason) != "" {
		return e.reason
	}
	return "授权已失效"
}

func (e decisionInvalidatedError) Unwrap() error { return errDecisionInvalidated }

func decisionInvalidated(reason string) error {
	return decisionInvalidatedError{reason: strings.TrimSpace(reason)}
}

func decisionInvalidatedReason(err error) string {
	var detailed decisionInvalidatedError
	if errors.As(err, &detailed) && strings.TrimSpace(detailed.reason) != "" {
		return detailed.reason
	}
	return "授权已失效"
}

// decisionCheck 在审批/自动授权决定事务内复核当前权限版本、账号归属、预算版本/有效期、
// Run 租约或停驻等待指针与执行范围；失租、撤权、账号/预算变化一律使旧授权失效，不能继续建单。
func (s *Service) decisionCheck(ctx context.Context, source string, c dto.ActionCard) func(tx *repository.Store, intent *dto.ActionIntent, approval *dto.Approval) error {
	return func(tx *repository.Store, intent *dto.ActionIntent, approval *dto.Approval) error {
		permission, err := tx.Permission(ctx, intent.UserID, intent.ProjectID, intent.ConversationID)
		if err != nil {
			return err
		}
		if permission.Mode == "read_only" {
			return decisionInvalidated("当前会话为只读模式，审批已失效")
		}
		if permission.Version != intent.PermissionVersion {
			return decisionInvalidated("会话权限已变更，旧审批已失效")
		}
		binding, hasBinding := dto.DecodeMediaAuthorizationBinding(intent.Command)
		now := time.Now().UTC()
		if intent.Stage == "media" && intent.Tool != "generate_media_batch" && !hasBinding {
			return decisionInvalidated("授权绑定信息缺失，审批已失效")
		}
		if intent.Runtime == "api" {
			if err := tx.LockRunForEvents(ctx, intent.RunID); err != nil {
				return err
			}
			run, found, err := tx.GetRun(ctx, intent.RunID)
			if err != nil {
				return err
			}
			if !found || run == nil || run.UserID != intent.UserID || run.ProjectID != intent.ProjectID || run.ConversationID != intent.ConversationID {
				return decisionInvalidated("执行轮次不存在或归属不匹配，审批已失效")
			}
			if run.Status == dto.RunStatusCancelled || run.Status == dto.RunStatusFailed {
				return decisionInvalidated("执行轮次已结束，审批已失效")
			}
			if run.BudgetExpiresAt != nil {
				if !now.Before(*run.BudgetExpiresAt) {
					return decisionInvalidated("本轮预算授权已过期，审批已失效")
				}
				if run.BudgetPermissionVersion != permission.Version {
					return decisionInvalidated("轮次权限版本已变更，审批已失效")
				}
			}
			if hasBinding && binding.BudgetScopeKey != "" {
				if binding.BudgetScopeKey != dto.APITurnBudgetScopeKey(run.ID) || binding.PermissionVersion != intent.PermissionVersion ||
					(binding.TurnID != "" && run.AgentTurnID != "" && binding.TurnID != run.AgentTurnID) {
					return decisionInvalidated("授权作用域或轮次不匹配，审批已失效")
				}
				if binding.BudgetVersion > 0 && run.BudgetVersion > 0 && binding.BudgetVersion != run.BudgetVersion {
					return decisionInvalidated("本轮预算已变更，旧审批已失效")
				}
			}
			if source == payment.AuthorizationAuto {
				if intent.Stage == "canvas" {
					var canvasCmd frozenCanvas
					if json.Unmarshal([]byte(intent.Command), &canvasCmd) != nil ||
						canvasCmd.LeaseOwner == "" || canvasCmd.LeaseEpoch <= 0 ||
						run.LeaseOwner != canvasCmd.LeaseOwner || run.LeaseEpoch != canvasCmd.LeaseEpoch ||
						run.LeaseExpiresAt == nil || !now.Before(*run.LeaseExpiresAt) || !isActiveRunStatusText(run.Status) {
						return decisionInvalidated("执行租约已失效，自动操作已取消")
					}
				} else if !hasBinding || binding.LeaseOwner == "" || binding.LeaseEpoch <= 0 ||
					run.LeaseOwner != binding.LeaseOwner || run.LeaseEpoch != binding.LeaseEpoch ||
					run.LeaseExpiresAt == nil || !now.Before(*run.LeaseExpiresAt) || !isActiveRunStatusText(run.Status) {
					return decisionInvalidated("执行租约已失效，自动扣费已取消")
				}
			} else {
				waiting, found, waitErr := tx.GetWaitingCallByApproval(ctx, approval.ID)
				if waitErr != nil {
					return waitErr
				}
				var pointerOK bool
				if found && waiting != nil {
					var ptrErr error
					pointerOK, ptrErr = tx.WaitingCallMatchesRunPointer(ctx, run.ID, run.WaitingCallID, waiting.ID)
					if ptrErr != nil {
						return ptrErr
					}
				}
				// 多等待屏障下同一 Run 允许并存多个活跃 waiting_call（如并列审批卡或兄弟媒体在途）：
				// 校验归属、审批版本、有效期、等待指针（支持同 Run 活跃兄弟队首）与 waiting 活跃态，
				// 指针被篡改或指向无效孤儿调用时立即失效审批。
				if !found || waiting == nil || waiting.RunID != run.ID || waiting.FormID != approval.ID || waiting.FormVersion != intent.Version ||
					!pointerOK || !now.Before(waiting.ExpiresAt) || waiting.Status != dto.WaitingCallStatusWaiting {
					return decisionInvalidated("审批等待已过期或状态已变更")
				}
				// 涵盖 waiting_approval / waiting_input / waiting_media（兄弟媒体在途停驻态）全部停驻等待态。
				parked := agentservice.IsWaitingStatus(run.Status)
				activeLeaseValid := run.LeaseOwner != "" && run.LeaseEpoch > 0 && run.LeaseExpiresAt != nil && now.Before(*run.LeaseExpiresAt)
				// 重报价新卡（binding.LeaseOwner == ""）在有效等待指针且 Run 非终态下允许批准（P1-3）。
				if hasBinding && binding.LeaseOwner != "" {
					activeLeaseValid = activeLeaseValid && binding.LeaseEpoch > 0 &&
						run.LeaseOwner == binding.LeaseOwner && run.LeaseEpoch == binding.LeaseEpoch
				}
				if !parked && !activeLeaseValid {
					return decisionInvalidated("执行状态已变更，当前审批已失效")
				}
			}
			return nil
		}
		if intent.Stage != "media" {
			return nil
		}
		if !hasBinding || binding.BudgetScopeKey == "" {
			return decisionInvalidated("外部授权绑定信息缺失，审批已失效")
		}
		budget, found, err := tx.GetTurnBudgetForUpdate(ctx, binding.BudgetScopeKey)
		if err != nil {
			return err
		}
		convMatched := budget.ConversationID == intent.ConversationID ||
			(intent.PermissionVersion == 0 && budget.ConversationID == dto.ExternalDirectBudgetConversationID)
		if !found || budget == nil || budget.UserID != intent.UserID || budget.ProjectID != intent.ProjectID || !convMatched ||
			budget.Runtime != dto.TurnBudgetRuntimeExternal || budget.Version != binding.BudgetVersion ||
			budget.PermissionVersion != intent.PermissionVersion || budget.ExecutionID != binding.ExecutionID ||
			budget.RunID != binding.RunID || binding.RunID != intent.RunID ||
			(binding.TurnID != "" && binding.TurnID != budget.AgentTurnID) ||
			!now.Before(budget.ExpiresAt) ||
			(budget.MaxCreditsMicrocredits != binding.MaxCreditsMicrocredits || budget.MaxGenerationTasks != binding.MaxGenerationTasks || budget.MaxVideoSeconds != binding.MaxVideoSeconds) {
			return decisionInvalidated("外部轮次预算或权限已变更，审批已失效")
		}
		return nil
	}
}

func isActiveRunStatusText(status string) bool {
	return status == dto.RunStatusQueued || status == dto.RunStatusRunning
}

// convergeRejectedPendingApproval 在授权前置复核因预算/权限/预算版本等确定拒绝时，
// 把待审批卡片置为失效并收敛等待，避免留下无限等待卡；不创建任务或预扣费。
func (s *Service) convergeRejectedPendingApproval(ctx context.Context, c dto.ActionCard, code, reason string, now time.Time) {
	if c.Intent.Stage != "media" {
		return
	}
	code = strings.TrimSpace(code)
	if code == "" {
		code = string(kernel.ReasonAgentBudgetExceeded)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "授权已失效"
	}
	changed := false
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		ok, invalidateErr := tx.InvalidatePendingApprovalTx(ctx, c.Approval.ID, c.Intent.ID, reason, now)
		if invalidateErr != nil {
			return invalidateErr
		}
		changed = ok
		return nil
	})
	if err != nil || !changed {
		return
	}
	if latest, loadErr := s.store.ActionCards(ctx, c.Intent.UserID, c.Intent.ProjectID, c.Intent.ConversationID, c.Approval.ID); loadErr == nil && len(latest) == 1 {
		s.finishApprovalWaiting(ctx, &latest[0], "invalidated", false, "invalidated", map[string]any{
			"decision": "invalidated", "code": code, "message": reason,
		})
	}
}

// invalidateFailedApprovedAction 在已批准授权执行前事务回滚后关闭未消费尝试与审批，
// 防止 approved+ready 被恢复 worker 反复重放；未知提交（claimed/unconfirmed）不在此处理。
func (s *Service) invalidateFailedApprovedAction(ctx context.Context, c dto.ActionCard, reason string) {
	if c.Intent.Stage != "media" {
		return
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "授权执行失败"
	}
	if err := s.store.InvalidateApprovedAction(ctx, c.Approval.ID, c.Intent.ID, reason, time.Now().UTC()); err != nil {
		return
	}
	if latest, loadErr := s.store.ActionCards(ctx, c.Intent.UserID, c.Intent.ProjectID, c.Intent.ConversationID, c.Approval.ID); loadErr == nil && len(latest) == 1 {
		s.finishApprovalWaiting(ctx, &latest[0], "invalidated", false, "invalidated", map[string]any{
			"decision": "invalidated", "message": reason,
		})
	}
}
