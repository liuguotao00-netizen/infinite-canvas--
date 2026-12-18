package repository

import (
	"mfncanvas/internal/model"
)

func CountUserTasks(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	if err := db.Model(&model.Task{}).Where("user_id = ?", userID).Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

func SumUserTaskBytes(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	add := func(query string, args ...any) error {
		var part int64
		if err := db.Raw(query, args...).Scan(&part).Error; err != nil {
			return err
		}
		total += part
		return nil
	}
	if err := add(`SELECT COALESCE(SUM(storage_bytes),0) FROM tasks WHERE user_id = ?`, userID); err != nil {
		return 0, err
	}
	if err := add(`SELECT COALESCE(SUM(storage_bytes),0) FROM image_generation_logs WHERE user_id = ?`, userID); err != nil {
		return 0, err
	}
	if err := add(`SELECT COALESCE(SUM(storage_bytes),0) FROM video_generation_logs WHERE user_id = ?`, userID); err != nil {
		return 0, err
	}
	if err := add(`SELECT COALESCE(SUM(storage_bytes),0) FROM api_call_logs WHERE user_id = ?`, userID); err != nil {
		return 0, err
	}
	return total, nil
}
