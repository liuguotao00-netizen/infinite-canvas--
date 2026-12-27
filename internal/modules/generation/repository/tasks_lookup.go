package repository

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
)

// FindVisibleTasksByClientTaskID 按用户与客户端任务号查询未隐藏任务的 ID 与输入快照，
// 最多返回 limit 条记录，供调用方做唯一归属校验。
func (store *Store) FindVisibleTasksByClientTaskID(ctx context.Context, userID, clientTaskID string, limit int) ([]generationdto.Task, error) {
	if limit <= 0 {
		limit = 2
	}
	db := store.DB()
	if ctx != nil {
		db = db.WithContext(ctx)
	}
	var rows []generationmodel.Task
	if err := db.Model(&generationmodel.Task{}).
		Where("user_id = ? AND client_task_id = ? AND user_hidden_at IS NULL", userID, clientTaskID).
		Select("id", "input_json").
		Limit(limit).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]generationdto.Task, len(rows))
	for i := range rows {
		out[i] = generationdto.Task(rows[i])
	}
	return out, nil
}

// GetTaskStatusForUser 在当前连接或事务内按用户归属只读查询指定任务状态。
func (store *Store) GetTaskStatusForUser(ctx context.Context, userID, taskID string) (string, bool, error) {
	userID = strings.TrimSpace(userID)
	taskID = strings.TrimSpace(taskID)
	if store == nil || store.DB() == nil || userID == "" || taskID == "" {
		return "", false, nil
	}
	db := store.DB()
	if ctx != nil {
		db = db.WithContext(ctx)
	}
	var row struct {
		Status string
	}
	err := db.Model(&generationmodel.Task{}).
		Select("status").
		Where("id = ? AND user_id = ?", taskID, userID).
		Take(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	return strings.TrimSpace(row.Status), true, nil
}
