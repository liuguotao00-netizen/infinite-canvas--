package repository

import (
	"context"
	"strings"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
)

func (store *Store) CountUserTasks(userID string) (int64, error) {
	db := store.DB()
	var total int64
	if err := quotaUserTaskQuery(db.Model(&generationmodel.Task{}), userID).Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

// CountUserTasksByTypesAndStatuses 使用纯 SELECT COUNT(*) 按用户、任务类型与状态集合统计任务数量，
// 配合 idx_tasks_user_status_created 索引避免拉回完整任务行，用于热路径并发流控统计。
func (store *Store) CountUserTasksByTypesAndStatuses(ctx context.Context, userID string, types, statuses []string) (int64, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return 0, nil
	}
	db := store.DB()
	if ctx != nil {
		db = db.WithContext(ctx)
	}
	query := db.Model(&generationmodel.Task{}).Where("user_id = ?", userID)
	if len(types) > 0 {
		query = query.Where("type IN ?", types)
	}
	if len(statuses) > 0 {
		query = query.Where("status IN ?", statuses)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

func (store *Store) SumUserTaskBytes(userID string) (int64, error) {
	db := store.DB()
	var total int64
	add := func(query string, args ...any) error {
		var part int64
		if err := db.Raw(query, args...).Scan(&part).Error; err != nil {
			return err
		}
		total += part
		return nil
	}
	if err := add(`SELECT COALESCE(SUM(storage_bytes),0) FROM tasks WHERE user_id = ? AND execution_kind <> ? AND user_hidden_at IS NULL`, userID, generationdto.ExecutionKindAgentDraft); err != nil {
		return 0, err
	}
	if err := add(`SELECT COALESCE(SUM(storage_bytes),0) FROM image_generation_logs WHERE user_id = ?`, userID); err != nil {
		return 0, err
	}
	if err := add(`SELECT COALESCE(SUM(storage_bytes),0) FROM video_generation_logs WHERE user_id = ?`, userID); err != nil {
		return 0, err
	}
	return total, nil
}
