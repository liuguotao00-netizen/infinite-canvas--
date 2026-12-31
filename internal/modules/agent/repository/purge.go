package repository

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

const agentDeleteIDBatchSize = 5000

// deleteByIDBatches 按 5000 个 ID 一批循环执行删除/查询，防止超过 PostgreSQL 65535 参数上限。
func deleteByIDBatches(ids []string, fn func(batch []string) error) error {
	for start := 0; start < len(ids); start += agentDeleteIDBatchSize {
		end := start + agentDeleteIDBatchSize
		if end > len(ids) {
			end = len(ids)
		}
		if err := fn(ids[start:end]); err != nil {
			return err
		}
	}
	return nil
}

// DeleteProjectsDataTx 在调用方事务内彻底删除指定用户在给定画布下的全部 Agent 数据。
func DeleteProjectsDataTx(ctx context.Context, tx *gorm.DB, userID string, projectIDs []string) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return errors.New("userID 不能为空")
	}
	ids := make([]string, 0, len(projectIDs))
	for _, id := range projectIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			ids = append(ids, trimmed)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var runIDs []string
	if err := deleteByIDBatches(ids, func(batch []string) error {
		var chunk []string
		if err := tx.WithContext(ctx).Model(&agentmodel.AgentRun{}).
			Where("user_id = ? AND project_id IN ?", userID, batch).
			Pluck("id", &chunk).Error; err != nil {
			return err
		}
		runIDs = append(runIDs, chunk...)
		return nil
	}); err != nil {
		return err
	}
	txStore := &Store{db: tx}
	if len(runIDs) > 0 {
		if err := txStore.DeleteRunArtifacts(ctx, runIDs); err != nil {
			return err
		}
		if err := deleteByIDBatches(runIDs, func(batch []string) error {
			return tx.WithContext(ctx).Where("user_id = ? AND id IN ?", userID, batch).Delete(&agentmodel.AgentRun{}).Error
		}); err != nil {
			return err
		}
	}
	var intentIDs []string
	if err := deleteByIDBatches(ids, func(batch []string) error {
		var chunk []string
		if err := tx.WithContext(ctx).Model(&agentmodel.ActionIntent{}).
			Where("user_id = ? AND project_id IN ?", userID, batch).
			Pluck("id", &chunk).Error; err != nil {
			return err
		}
		intentIDs = append(intentIDs, chunk...)
		return nil
	}); err != nil {
		return err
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
			return err
		}
	}
	return deleteByIDBatches(ids, func(batch []string) error {
		if err := tx.WithContext(ctx).Where("user_id = ? AND project_id IN ?", userID, batch).Delete(&agentmodel.WaitingCall{}).Error; err != nil {
			return err
		}
		if err := tx.WithContext(ctx).Where("user_id = ? AND project_id IN ?", userID, batch).Delete(&agentmodel.MediaBatch{}).Error; err != nil {
			return err
		}
		if err := tx.WithContext(ctx).Where("user_id = ? AND project_id IN ?", userID, batch).Delete(&agentmodel.ConversationWork{}).Error; err != nil {
			return err
		}
		if err := tx.WithContext(ctx).Where("user_id = ? AND project_id IN ?", userID, batch).Delete(&agentmodel.ProjectCheckpoint{}).Error; err != nil {
			return err
		}
		if err := tx.WithContext(ctx).Where("user_id = ? AND project_id IN ?", userID, batch).Delete(&agentmodel.SessionPermission{}).Error; err != nil {
			return err
		}
		if err := tx.WithContext(ctx).Where("user_id = ? AND project_id IN ?", userID, batch).Delete(&agentmodel.TurnBudget{}).Error; err != nil {
			return err
		}
		if err := tx.WithContext(ctx).Where("user_id = ? AND project_id IN ?", userID, batch).Delete(&agentmodel.ConversationDeletion{}).Error; err != nil {
			return err
		}
		if err := tx.WithContext(ctx).Where("user_id = ? AND canvas_id IN ?", userID, batch).Delete(&agentmodel.AgentCanvasMutation{}).Error; err != nil {
			return err
		}
		if err := tx.WithContext(ctx).Where("user_id = ? AND canvas_id IN ?", userID, batch).Delete(&agentmodel.AgentCanvasMemorySettings{}).Error; err != nil {
			return err
		}
		if err := tx.WithContext(ctx).Where("user_id = ? AND canvas_id IN ?", userID, batch).Delete(&agentmodel.AgentMemoryCandidate{}).Error; err != nil {
			return err
		}
		return tx.WithContext(ctx).Where("user_id = ? AND scope = ? AND canvas_id IN ?", userID, agentdto.AgentProfileScopeCanvas, batch).Delete(&agentmodel.AgentProfile{}).Error
	})
}

// DeleteUserDataTx 在调用方事务内彻底删除指定用户的全部 Agent 数据（含记忆与偏好）。
func DeleteUserDataTx(ctx context.Context, tx *gorm.DB, userID string) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return errors.New("userID 不能为空")
	}
	var runIDs []string
	if err := tx.WithContext(ctx).Model(&agentmodel.AgentRun{}).
		Where("user_id = ?", userID).
		Pluck("id", &runIDs).Error; err != nil {
		return err
	}
	txStore := &Store{db: tx}
	if len(runIDs) > 0 {
		if err := txStore.DeleteRunArtifacts(ctx, runIDs); err != nil {
			return err
		}
		if err := deleteByIDBatches(runIDs, func(batch []string) error {
			return tx.WithContext(ctx).Where("user_id = ? AND id IN ?", userID, batch).Delete(&agentmodel.AgentRun{}).Error
		}); err != nil {
			return err
		}
	}
	var intentIDs []string
	if err := tx.WithContext(ctx).Model(&agentmodel.ActionIntent{}).
		Where("user_id = ?", userID).
		Pluck("id", &intentIDs).Error; err != nil {
		return err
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
			return err
		}
	}
	if err := tx.WithContext(ctx).Where("user_id = ?", userID).Delete(&agentmodel.WaitingCall{}).Error; err != nil {
		return err
	}
	if err := tx.WithContext(ctx).Where("user_id = ?", userID).Delete(&agentmodel.MediaBatch{}).Error; err != nil {
		return err
	}
	if err := tx.WithContext(ctx).Where("user_id = ?", userID).Delete(&agentmodel.ConversationWork{}).Error; err != nil {
		return err
	}
	if err := tx.WithContext(ctx).Where("user_id = ?", userID).Delete(&agentmodel.ProjectCheckpoint{}).Error; err != nil {
		return err
	}
	if err := tx.WithContext(ctx).Where("user_id = ?", userID).Delete(&agentmodel.SessionPermission{}).Error; err != nil {
		return err
	}
	if err := tx.WithContext(ctx).Where("user_id = ?", userID).Delete(&agentmodel.TurnBudget{}).Error; err != nil {
		return err
	}
	if err := tx.WithContext(ctx).Where("user_id = ?", userID).Delete(&agentmodel.ConversationDeletion{}).Error; err != nil {
		return err
	}
	if err := tx.WithContext(ctx).Where("user_id = ?", userID).Delete(&agentmodel.AgentCanvasMutation{}).Error; err != nil {
		return err
	}
	if err := tx.WithContext(ctx).Where("user_id = ?", userID).Delete(&agentmodel.AgentCanvasMemorySettings{}).Error; err != nil {
		return err
	}
	if err := tx.WithContext(ctx).Where("user_id = ?", userID).Delete(&agentmodel.AgentMemoryCandidate{}).Error; err != nil {
		return err
	}
	if err := tx.WithContext(ctx).Where("user_id = ?", userID).Delete(&agentmodel.AgentProfile{}).Error; err != nil {
		return err
	}
	if err := tx.WithContext(ctx).Where("user_id = ?", userID).Delete(&agentmodel.AgentMemoryRevision{}).Error; err != nil {
		return err
	}
	return tx.WithContext(ctx).Where("user_id = ?", userID).Delete(&agentmodel.AgentMemoryDocument{}).Error
}
