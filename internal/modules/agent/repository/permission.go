package repository

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/shared/agentbudget"
)

// PermissionWithExplicit 读取会话权限配置，同时返回用户是否曾显式持久化过该会话的权限记录。
func (s *Store) PermissionWithExplicit(ctx context.Context, user, project, conversation string) (dto.SessionPermission, bool, error) {
	var p agentmodel.SessionPermission
	err := s.db.WithContext(ctx).Where("user_id=? AND project_id=? AND conversation_id=?", user, project, conversation).Take(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return dto.SessionPermission{
			UserID:                 user,
			ProjectID:              project,
			ConversationID:         conversation,
			Version:                0,
			Mode:                   "request_approval",
			MaxCreditsMicrocredits: agentbudget.DefaultMaxCreditsMicrocredits,
		}, false, nil
	}
	if err != nil {
		return dto.SessionPermission{}, false, err
	}
	return dto.SessionPermission(p), true, nil
}

func (s *Store) Permission(ctx context.Context, user, project, conversation string) (dto.SessionPermission, error) {
	perm, _, err := s.PermissionWithExplicit(ctx, user, project, conversation)
	return perm, err
}

// HasExplicitReadOnlyPermission 检查用户在当前画布是否已显式保存过任意只读保护会话，
// 防止外部可信通道通过更换随机 conversationId 绕过画布级只读保护。
func (s *Store) HasExplicitReadOnlyPermission(ctx context.Context, user, project string) (bool, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&agentmodel.SessionPermission{}).
		Where("user_id=? AND project_id=? AND mode=?", user, project, "read_only").
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// SetPermission 以单调版本 CAS 保存会话权限与用户确认预算：
//   - 若会话已进入删除墓碑则直接返回 ErrConversationDeleted 拒绝复用；
//   - 将旧权限版本的 pending 审批以及尚未执行的 approved+ready 审批统一置为 invalidated，
//     同时将关联的 waiting/ready 尝试置为 closed，避免 Approval=approved / Attempt=closed 状态割裂；
//   - 返回本次失效的审批 ID 列表供应用层关闭相关 waiting 并唤醒停驻 Run；
//   - 任一预算维度变化时在同一事务同步该会话的外部轮次预算记录。
func (s *Store) SetPermission(ctx context.Context, p dto.SessionPermission) ([]string, error) {
	var invalidatedApprovalIDs []string
	err := s.Transaction(ctx, func(tx *Store) error {
		if err := ensureConversationNotDeletedTx(ctx, tx.db, p.UserID, p.ProjectID, p.ConversationID); err != nil {
			return err
		}
		db := tx.db.WithContext(ctx)
		previous, err := tx.Permission(ctx, p.UserID, p.ProjectID, p.ConversationID)
		if err != nil {
			return err
		}
		if p.MaxCreditsMicrocredits < 0 || p.MaxGenerationTasks < 0 || p.MaxVideoSeconds < 0 {
			return errors.New("会话预算不能为负数")
		}
		if p.Mode != "read_only" && p.MaxCreditsMicrocredits <= 0 {
			return errors.New("本轮积分上限必须大于 0")
		}
		v := p.Version
		p.Version++
		var r *gorm.DB
		if v == 0 {
			r = db.Clauses(clause.OnConflict{DoNothing: true}).Create((*agentmodel.SessionPermission)(&p))
		} else {
			r = db.Model(&agentmodel.SessionPermission{}).Where("user_id=? AND project_id=? AND conversation_id=? AND version=?", p.UserID, p.ProjectID, p.ConversationID, v).
				Updates(map[string]any{
					"mode":                     p.Mode,
					"version":                  p.Version,
					"max_credits_microcredits": p.MaxCreditsMicrocredits,
					"max_generation_tasks":     p.MaxGenerationTasks,
					"max_video_seconds":        p.MaxVideoSeconds,
				})
		}
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		now := time.Now().UTC()
		intents := db.Model(&agentmodel.ActionIntent{}).Select("id").Where("user_id=? AND project_id=? AND conversation_id=? AND permission_version<?", p.UserID, p.ProjectID, p.ConversationID, p.Version)
		readyAttemptIntents := db.Model(&agentmodel.ExecutionAttempt{}).Select("intent_id").Where("intent_id IN (?) AND state=?", intents, "ready")
		var approvalIDs []string
		if err := db.Model(&agentmodel.Approval{}).
			Where("intent_id IN (?) AND (state=? OR (state=? AND intent_id IN (?)))", intents, "pending", "approved", readyAttemptIntents).
			Pluck("id", &approvalIDs).Error; err != nil {
			return err
		}
		if len(approvalIDs) > 0 {
			if err := db.Model(&agentmodel.Approval{}).
				Where("id IN ?", approvalIDs).
				Updates(map[string]any{"state": "invalidated", "decided_at": now, "reason": "权限变更"}).Error; err != nil {
				return err
			}
		}
		invalidatedApprovalIDs = approvalIDs
		if err := db.Model(&agentmodel.ExecutionAttempt{}).
			Where("intent_id IN (?) AND state IN ?", intents, []string{"waiting", "ready"}).
			Updates(map[string]any{"state": "closed", "updated_at": now}).Error; err != nil {
			return err
		}
		budgetChanges := map[string]any{}
		runBudgetChanges := map[string]any{}
		if previous.MaxCreditsMicrocredits != p.MaxCreditsMicrocredits {
			budgetChanges["max_credits_microcredits"] = p.MaxCreditsMicrocredits
			runBudgetChanges["max_credits"] = float64(p.MaxCreditsMicrocredits) / float64(agentbudget.CreditScale)
		}
		if previous.MaxGenerationTasks != p.MaxGenerationTasks {
			budgetChanges["max_generation_tasks"] = p.MaxGenerationTasks
			runBudgetChanges["max_generation_tasks"] = p.MaxGenerationTasks
		}
		if previous.MaxVideoSeconds != p.MaxVideoSeconds {
			budgetChanges["max_video_seconds"] = p.MaxVideoSeconds
			runBudgetChanges["max_video_seconds"] = p.MaxVideoSeconds
		}
		// 业内标准：用户主动在非只读模式下变更会话权限/预算时，同事务将同会话非终态 API Run 原子重绑至新权限版本并递增 budget_version：
		// - 旧权限/旧预算版本的审批与在途授权命令立即失效，零越权风险；
		// - 仅覆盖用户本次显式修改的预算维度，未修改维度保留 Run 原有收紧上限；
		// - 后续新动作立即按最新模式（auto / request_approval）生效，不再出现“新弹审批卡永远 invalidated 死锁”或切 auto 不生效。
		if p.Mode != "read_only" {
			runBudgetChanges["budget_permission_version"] = p.Version
			runBudgetChanges["budget_version"] = gorm.Expr("CASE WHEN budget_version > 0 THEN budget_version + 1 ELSE 2 END")
			runBudgetChanges["updated_at"] = now
			if err := db.Model(&agentmodel.AgentRun{}).
				Where("user_id=? AND project_id=? AND conversation_id=? AND status NOT IN ?",
					p.UserID, p.ProjectID, p.ConversationID,
					[]string{dto.RunStatusCompleted, dto.RunStatusFailed, dto.RunStatusCancelled}).
				Updates(runBudgetChanges).Error; err != nil {
				return err
			}
		}
		if len(budgetChanges) == 0 {
			return nil
		}
		budget, found, budgetErr := tx.GetTurnBudgetForUpdate(ctx, dto.ExternalTurnBudgetScopeKey(p.UserID, p.ProjectID, p.ConversationID))
		if budgetErr != nil || !found || budget == nil {
			return budgetErr
		}
		budgetChanges["version"] = budget.Version + 1
		budgetChanges["permission_version"] = p.Version
		budgetChanges["updated_at"] = now
		ok, updateErr := tx.UpdateTurnBudgetCAS(ctx, budget.ScopeKey, budget.Version, budgetChanges)
		if updateErr != nil {
			return updateErr
		}
		if !ok {
			return errors.New("轮次预算已变化，请重试")
		}
		return nil
	})
	return invalidatedApprovalIDs, err
}
func (s *Store) HasPending(ctx context.Context, user, run string) (bool, error) {
	var n int64
	db := s.db.WithContext(ctx)
	scope := db.Model(&agentmodel.ActionIntent{}).Select("id").Where("user_id=? AND run_id=?", user, run)
	e := db.Model(&agentmodel.Approval{}).Where("intent_id IN (?) AND state=? AND expires_at>?", scope, "pending", time.Now().UTC()).Count(&n).Error
	return n > 0, e
}
