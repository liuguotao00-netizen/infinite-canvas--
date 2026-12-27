package repository

import (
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
