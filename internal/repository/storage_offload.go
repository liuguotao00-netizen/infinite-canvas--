package repository

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

// ListResourceOffloadJobs 按状态分页列出 Resource 补传任务。
func ListResourceOffloadJobs(query model.Query) ([]model.ResourceOffloadJob, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	tx := db.Model(&model.ResourceOffloadJob{})
	if status := query.Status; status != "" {
		tx = tx.Where("status = ?", status)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.ResourceOffloadJob
	if err := tx.Order("created_at desc").Offset((query.Page - 1) * query.PageSize).Limit(query.PageSize).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	if items == nil {
		items = []model.ResourceOffloadJob{}
	}
	return items, total, nil
}

// CancelResourceOffloadJob 仅当任务仍为 pending 时标记为 cancelled。
func CancelResourceOffloadJob(id string) (*model.ResourceOffloadJob, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, ErrOffloadJobNotFound
	}
	now := time.Now().UTC()
	updated := db.Model(&model.ResourceOffloadJob{}).Where("id = ? AND status = ?", id, model.ResourceOffloadPending).Updates(map[string]any{
		"status":     model.ResourceOffloadCancelled,
		"updated_at": now,
	})
	if updated.Error != nil {
		return nil, updated.Error
	}
	if updated.RowsAffected == 0 {
		var existing model.ResourceOffloadJob
		if err := db.Where("id = ?", id).First(&existing).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrOffloadJobNotFound
			}
			return nil, err
		}
		return nil, ErrOffloadJobNotPending
	}
	var job model.ResourceOffloadJob
	if err := db.Where("id = ?", id).First(&job).Error; err != nil {
		return nil, err
	}
	return &job, nil
}
