package repository

import (
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	taskstate "mfncanvas/internal/shared/taskstate"
	"strings"
	"time"
)

// SaveTaskMediaCheckpoint 在任务租约内写下可重下的作品地址。失败不改变任务状态。
func (store *Store) SaveTaskMediaCheckpoint(task *generationdto.Task, encrypted, stage string) error {
	if task == nil || strings.TrimSpace(task.ID) == "" {
		return ErrTaskStateConflict
	}
	db := store.DB()
	result := taskLeaseWriter(db.Model(&generationmodel.Task{}), task.LeaseOwner).
		Where("id = ? AND user_id = ? AND status = ? AND route_run = ?", task.ID, task.UserID, taskstate.TaskStatusRunning, task.RouteRun).
		Updates(map[string]any{
			"media_recovery_json": encrypted,
			"media_stage":         stage,
			"stage":               "作品已生成，正在保存",
			"updated_at":          time.Now(),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	task.MediaRecoveryJSON, task.MediaStage = encrypted, stage
	return nil
}

// RequeueTaskMediaRecovery 把保存失败的同一任务重新排队，不新建生成。
func (store *Store) RequeueTaskMediaRecovery(task *generationdto.Task, encrypted string) error {
	if task == nil || strings.TrimSpace(task.ID) == "" {
		return ErrTaskStateConflict
	}
	db := store.DB()
	now := time.Now()
	result := db.Model(&generationmodel.Task{}).
		Where("id = ? AND user_id = ? AND status = ? AND media_recovery_json = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?)", task.ID, task.UserID, taskstate.TaskStatusFailed, task.MediaRecoveryJSON, now).
		Updates(map[string]any{
			"status": taskstate.TaskStatusQueued, "stage": "等待恢复作品保存", "error": "", "progress": 90,
			"completed_at": nil, "next_poll_at": nil, "lease_owner": "", "lease_expires_at": nil,
			"media_recovery_json": encrypted, "updated_at": now,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	return recomputeTaskStorageBytes(db, task.ID)
}

// TasksWithPendingMediaCheckpoint 返回作品地址已记下、仍可能需要重新下载的任务。
func (store *Store) TasksWithPendingMediaCheckpoint(updatedSince time.Time, afterID string, limit int) ([]generationdto.Task, error) {
	db := store.DB()
	var err error
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	var tasks []generationmodel.Task
	query := db.Select("id", "user_id", "media_recovery_json").
		Where("COALESCE(media_recovery_json, '') <> '' AND status IN ? AND updated_at >= ?", []taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning, taskstate.TaskStatusFailed}, updatedSince)
	if strings.TrimSpace(afterID) != "" {
		query = query.Where("id > ?", strings.TrimSpace(afterID))
	}
	err = query.Order("id ASC").Limit(limit).Find(&tasks).Error
	return tasksToDTO(tasks), err
}
