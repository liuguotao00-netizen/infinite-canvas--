package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/platform/database"
)

func (s *Store) DeleteRunArtifacts(ctx context.Context, runIDs []string) error {
	return deleteByIDBatches(runIDs, func(batch []string) error {
		if err := s.db.WithContext(ctx).Where("run_id IN ?", batch).Delete(&agentmodel.AgentRunEvent{}).Error; err != nil {
			return err
		}
		if err := s.db.WithContext(ctx).Where("run_id IN ?", batch).Delete(&agentmodel.AgentToolCall{}).Error; err != nil {
			return err
		}
		if err := s.db.WithContext(ctx).Where("run_id IN ?", batch).Delete(&agentmodel.AgentPiSession{}).Error; err != nil {
			return err
		}
		if err := s.db.WithContext(ctx).Where("run_id IN ?", batch).Delete(&agentmodel.AgentCanvasMutation{}).Error; err != nil {
			return err
		}
		return s.db.WithContext(ctx).Where("run_id IN ?", batch).Delete(&agentmodel.AgentRunContext{}).Error
	})
}

// ErrPaymentUnresolved 表示会话/画布内仍存在待核对的收费执行尝试，禁止清理其审批与回执依据。
var ErrPaymentUnresolved = errors.New("agent conversation has unresolved paid attempt")

func normalizeScopeIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// HasUnresolvedPaymentTx 判断指定账号/画布/会话范围内是否存在未决收费执行依据：
// stage=media 的意图且尝试处于 ready（已批准待执行）、claimed（执行中）或 unconfirmed（结果待核对）。
// 等待审批（waiting）尚未产生扣费，可随会话取消清理；completed/failed/closed/undone 已终态，任务与账单事实保留在原业务模块。
func HasUnresolvedPaymentTx(ctx context.Context, tx *gorm.DB, userID string, projectIDs []string, conversationID string) (bool, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return false, errors.New("userID 不能为空")
	}
	query := tx.WithContext(ctx).
		Model(&agentmodel.ActionIntent{}).
		Joins("JOIN agent_execution_attempts ON agent_execution_attempts.intent_id = agent_action_intents.id").
		Where("agent_action_intents.user_id = ? AND agent_action_intents.stage = ?", userID, "media").
		Where("agent_execution_attempts.state IN ?", []string{"ready", "claimed", "unconfirmed"})
	if ids := normalizeScopeIDs(projectIDs); len(ids) > 0 {
		query = query.Where("agent_action_intents.project_id IN ?", ids)
	}
	if conversationID = strings.TrimSpace(conversationID); conversationID != "" {
		query = query.Where("agent_action_intents.conversation_id = ?", conversationID)
	}
	var count int64
	if err := query.Distinct("agent_action_intents.id").Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *Store) HasUnresolvedPayment(ctx context.Context, userID string, projectIDs []string, conversationID string) (bool, error) {
	return HasUnresolvedPaymentTx(ctx, s.db, userID, projectIDs, conversationID)
}

// ErrConversationDeleted 表示该 conversation_id 已进入删除中或已删除墓碑，禁止复用。
var ErrConversationDeleted = errors.New("agent conversation is deleted or deleting")

// ErrConversationDeletionInProgress 表示同一会话正在并发删除中。
var ErrConversationDeletionInProgress = errors.New("agent conversation deletion in progress")

const conversationDeletionClaimStaleAfter = 10 * time.Minute

func lockConversationScopeTx(tx *gorm.DB, userID, projectID, conversationID string) error {
	return database.AdvisoryXactLock(tx, "agent-conv-scope", userID+":"+projectID+":"+conversationID)
}

// ensureConversationNotDeletedTx 在写事务内串行校验墓碑：只要存在 deleting/deleted 墓碑立即返回 ErrConversationDeleted，
// 严禁覆盖墓碑或触发清库。
func ensureConversationNotDeletedTx(ctx context.Context, tx *gorm.DB, userID, projectID, conversationID string) error {
	userID = strings.TrimSpace(userID)
	projectID = strings.TrimSpace(projectID)
	conversationID = strings.TrimSpace(conversationID)
	if userID == "" || projectID == "" || conversationID == "" {
		return nil
	}
	if err := lockConversationScopeTx(tx, userID, projectID, conversationID); err != nil {
		return err
	}
	var count int64
	if err := tx.WithContext(ctx).Model(&agentmodel.ConversationDeletion{}).
		Where("user_id = ? AND project_id = ? AND conversation_id = ?", userID, projectID, conversationID).
		Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrConversationDeleted
	}
	return nil
}

// EnsureConversationNotDeleted 在事务或只读路径检查会话是否已被删除/正在删除。
func (s *Store) EnsureConversationNotDeleted(ctx context.Context, userID, projectID, conversationID string) error {
	return withOptionalTransaction(ctx, s.db, func(tx *gorm.DB) error {
		return ensureConversationNotDeletedTx(ctx, tx, userID, projectID, conversationID)
	})
}

// IsConversationDeleted 快速只读检查指定会话是否存在删除墓碑（deleting 或 deleted）。
func (s *Store) IsConversationDeleted(ctx context.Context, userID, projectID, conversationID string) (bool, error) {
	userID = strings.TrimSpace(userID)
	projectID = strings.TrimSpace(projectID)
	conversationID = strings.TrimSpace(conversationID)
	if userID == "" || projectID == "" || conversationID == "" {
		return false, nil
	}
	var count int64
	if err := s.db.WithContext(ctx).Model(&agentmodel.ConversationDeletion{}).
		Where("user_id = ? AND project_id = ? AND conversation_id = ?", userID, projectID, conversationID).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func findConversationDeletionTx(ctx context.Context, tx *gorm.DB, userID, projectID, conversationID string, forUpdate bool) (agentmodel.ConversationDeletion, bool, error) {
	userID = strings.TrimSpace(userID)
	projectID = strings.TrimSpace(projectID)
	conversationID = strings.TrimSpace(conversationID)
	if userID == "" || projectID == "" || conversationID == "" {
		return agentmodel.ConversationDeletion{}, false, nil
	}
	var row agentmodel.ConversationDeletion
	query := tx.WithContext(ctx)
	if forUpdate {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := query.Where("user_id = ? AND project_id = ? AND conversation_id = ?", userID, projectID, conversationID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return agentmodel.ConversationDeletion{}, false, nil
	}
	if err != nil {
		return agentmodel.ConversationDeletion{}, false, err
	}
	return row, true, nil
}

// ClaimConversationDeletion 在取消活跃 Run 前事务内校验无未决支付并落 deleting 墓碑：
//   - 若墓碑已处于 deleted，直接返回 alreadyDeleted=true（幂等）；
//   - 若墓碑处于未超期的 deleting，返回 ErrConversationDeletionInProgress；
//   - 若存在未决收费尝试，返回 ErrPaymentUnresolved 且不落墓碑、不改任何数据；
//   - 成功落 deleting 墓碑后，所有后续同 conversation_id 的新写入将被直接拒绝，绝不允许复用。
func (s *Store) ClaimConversationDeletion(ctx context.Context, userID, projectID, conversationID string) (bool, error) {
	userID = strings.TrimSpace(userID)
	projectID = strings.TrimSpace(projectID)
	conversationID = strings.TrimSpace(conversationID)
	if userID == "" || projectID == "" || conversationID == "" {
		return false, errors.New("会话删除范围不能为空")
	}
	alreadyDeleted := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockConversationScopeTx(tx, userID, projectID, conversationID); err != nil {
			return err
		}
		now := time.Now().UTC()
		existing, found, err := findConversationDeletionTx(ctx, tx, userID, projectID, conversationID, true)
		if err != nil {
			return err
		}
		if found {
			switch existing.State {
			case agentmodel.ConversationDeletionStateDeleted:
				alreadyDeleted = true
				return nil
			case agentmodel.ConversationDeletionStateDeleting:
				if existing.UpdatedAt.IsZero() || now.Sub(existing.UpdatedAt) < conversationDeletionClaimStaleAfter {
					return ErrConversationDeletionInProgress
				}
				// 超过接管时限的 deleting 墓碑视为失联残留，先复核未决支付后继续收尾。
			default:
				return errors.New("无效的会话删除状态")
			}
		}
		unresolved, err := HasUnresolvedPaymentTx(ctx, tx, userID, []string{projectID}, conversationID)
		if err != nil {
			return err
		}
		if unresolved {
			return ErrPaymentUnresolved
		}
		if found {
			res := tx.WithContext(ctx).Model(&agentmodel.ConversationDeletion{}).
				Where("id = ? AND state = ?", existing.ID, agentmodel.ConversationDeletionStateDeleting).
				Updates(map[string]any{"updated_at": now})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return ErrConversationDeletionInProgress
			}
			return nil
		}
		record := &agentmodel.ConversationDeletion{
			ID: uuid.NewString(), UserID: userID, ProjectID: projectID, ConversationID: conversationID,
			State: agentmodel.ConversationDeletionStateDeleting, CreatedAt: now, UpdatedAt: now,
		}
		res := tx.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(record)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			current, currentFound, findErr := findConversationDeletionTx(ctx, tx, userID, projectID, conversationID, false)
			if findErr != nil {
				return findErr
			}
			if currentFound && current.State == agentmodel.ConversationDeletionStateDeleted {
				alreadyDeleted = true
				return nil
			}
			return ErrConversationDeletionInProgress
		}
		return nil
	})
	return alreadyDeleted, err
}

// ReleaseConversationDeletionClaim 在最终清理前出现异常时撤销 deleting 墓碑以允许重试；永不删除 deleted 墓碑。
func (s *Store) ReleaseConversationDeletionClaim(ctx context.Context, userID, projectID, conversationID string) error {
	userID = strings.TrimSpace(userID)
	projectID = strings.TrimSpace(projectID)
	conversationID = strings.TrimSpace(conversationID)
	if userID == "" || projectID == "" || conversationID == "" {
		return nil
	}
	return s.db.WithContext(ctx).
		Where("user_id = ? AND project_id = ? AND conversation_id = ? AND state = ?",
			userID, projectID, conversationID, agentmodel.ConversationDeletionStateDeleting).
		Delete(&agentmodel.ConversationDeletion{}).Error
}

// FinalizeConversationDeletion 在事务内复核未决支付后物理清理会话数据，并将墓碑永久置为 deleted 防复用。
func (s *Store) FinalizeConversationDeletion(ctx context.Context, userID, projectID, conversationID string) (int64, error) {
	userID = strings.TrimSpace(userID)
	projectID = strings.TrimSpace(projectID)
	conversationID = strings.TrimSpace(conversationID)
	if userID == "" || projectID == "" || conversationID == "" {
		return 0, errors.New("会话删除范围不能为空")
	}
	var deleted int64
	outcome := ""
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockConversationScopeTx(tx, userID, projectID, conversationID); err != nil {
			return err
		}
		row, found, err := findConversationDeletionTx(ctx, tx, userID, projectID, conversationID, true)
		if err != nil {
			return err
		}
		if !found || row.State != agentmodel.ConversationDeletionStateDeleting {
			outcome = "skip"
			return nil
		}
		unresolved, err := HasUnresolvedPaymentTx(ctx, tx, userID, []string{projectID}, conversationID)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		if unresolved {
			if err := tx.WithContext(ctx).Where("id = ? AND state = ?", row.ID, agentmodel.ConversationDeletionStateDeleting).Delete(&agentmodel.ConversationDeletion{}).Error; err != nil {
				return err
			}
			outcome = "unresolved"
			return nil
		}
		deletedCount, err := deleteConversationScopeTx(ctx, tx, userID, projectID, conversationID)
		if err != nil {
			return err
		}
		res := tx.WithContext(ctx).Model(&agentmodel.ConversationDeletion{}).
			Where("id = ? AND state = ?", row.ID, agentmodel.ConversationDeletionStateDeleting).
			Updates(map[string]any{"state": agentmodel.ConversationDeletionStateDeleted, "updated_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrConversationDeletionInProgress
		}
		deleted = deletedCount
		return nil
	})
	if err != nil {
		return 0, err
	}
	if outcome == "unresolved" {
		return 0, ErrPaymentUnresolved
	}
	return deleted, nil
}

// DeleteConversationData 删除匹配范围内的 agent 会话数据（用于画布/账号级联清理），返回删除的 Run 数量。
// 保留独立长期记忆与 Profile；存在未决收费尝试时返回 ErrPaymentUnresolved 并保持全部数据不变。
func (s *Store) DeleteConversationData(ctx context.Context, userID, projectID, conversationID string) (int64, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return 0, errors.New("userID 不能为空")
	}
	projectID = strings.TrimSpace(projectID)
	conversationID = strings.TrimSpace(conversationID)
	if projectID == "" && conversationID == "" {
		return 0, errors.New("projectID 与 conversationID 不能同时为空")
	}
	var scopeProjects []string
	if projectID != "" {
		scopeProjects = []string{projectID}
	}
	var deleted int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		unresolved, err := HasUnresolvedPaymentTx(ctx, tx, userID, scopeProjects, conversationID)
		if err != nil {
			return err
		}
		if unresolved {
			return ErrPaymentUnresolved
		}
		deleted, err = deleteConversationScopeTx(ctx, tx, userID, projectID, conversationID)
		return err
	})
	return deleted, err
}

func deleteConversationScopeTx(ctx context.Context, tx *gorm.DB, userID, projectID, conversationID string) (int64, error) {
	var deleted int64
	scopeQuery := func(model any) *gorm.DB {
		query := tx.WithContext(ctx).Model(model).Where("user_id = ?", userID)
		if projectID != "" {
			query = query.Where("project_id = ?", projectID)
		}
		if conversationID != "" {
			query = query.Where("conversation_id = ?", conversationID)
		}
		return query
	}
	var runIDs []string
	if err := scopeQuery(&agentmodel.AgentRun{}).Pluck("id", &runIDs).Error; err != nil {
		return 0, err
	}
	txStore := &Store{db: tx}
	if len(runIDs) > 0 {
		if err := txStore.DeleteRunArtifacts(ctx, runIDs); err != nil {
			return 0, err
		}
		if err := deleteByIDBatches(runIDs, func(batch []string) error {
			res := tx.WithContext(ctx).Where("user_id = ? AND id IN ?", userID, batch).Delete(&agentmodel.AgentRun{})
			if res.Error != nil {
				return res.Error
			}
			deleted += res.RowsAffected
			return nil
		}); err != nil {
			return 0, err
		}
	}
	var intentIDs []string
	if err := scopeQuery(&agentmodel.ActionIntent{}).Pluck("id", &intentIDs).Error; err != nil {
		return 0, err
	}
	if len(intentIDs) > 0 {
		if err := deleteByIDBatches(intentIDs, func(batch []string) error {
			if err := tx.WithContext(ctx).Where("intent_id IN ?", batch).Delete(&agentmodel.Approval{}).Error; err != nil {
				return err
			}
			if err := tx.WithContext(ctx).Where("intent_id IN ?", batch).Delete(&agentmodel.ExecutionAttempt{}).Error; err != nil {
				return err
			}
			return tx.WithContext(ctx).Where("user_id = ? AND id IN ?", userID, batch).Delete(&agentmodel.ActionIntent{}).Error
		}); err != nil {
			return 0, err
		}
	}
	for _, model := range []any{
		&agentmodel.WaitingCall{},
		&agentmodel.ConversationWork{},
		&agentmodel.ProjectCheckpoint{},
		&agentmodel.SessionPermission{},
		&agentmodel.TurnBudget{},
	} {
		if err := scopeQuery(model).Delete(model).Error; err != nil {
			return 0, err
		}
	}
	mutationQuery := tx.WithContext(ctx).Model(&agentmodel.AgentCanvasMutation{}).Where("user_id = ?", userID)
	if projectID != "" {
		mutationQuery = mutationQuery.Where("canvas_id = ?", projectID)
	}
	if conversationID != "" {
		mutationQuery = mutationQuery.Where("conversation_id = ?", conversationID)
	}
	if err := mutationQuery.Delete(&agentmodel.AgentCanvasMutation{}).Error; err != nil {
		return 0, err
	}
	return deleted, nil
}
