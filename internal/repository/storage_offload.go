package repository

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

// ListStorageOffloadJobs 按状态分页列出补传任务。
func ListStorageOffloadJobs(query model.Query) ([]model.StorageOffloadJob, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	query.Normalize()
	tx := db.Model(&model.StorageOffloadJob{})
	if status := strings.TrimSpace(query.Status); status != "" {
		tx = tx.Where("status = ?", status)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.StorageOffloadJob
	err = tx.Order("created_at desc").Offset(query.Offset()).Limit(query.PageSize).Find(&items).Error
	if items == nil {
		items = []model.StorageOffloadJob{}
	}
	return items, total, err
}

// CancelStorageOffloadJob 仅当任务仍为 pending 时标记为 cancelled。
func CancelStorageOffloadJob(id string) (*model.StorageOffloadJob, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, ErrOffloadJobNotFound
	}
	now := time.Now().UTC().Format(time.RFC3339)
	updated := db.Model(&model.StorageOffloadJob{}).Where("id = ? AND status = ?", id, model.StorageOffloadPending).Updates(map[string]any{
		"status":     model.StorageOffloadCancelled,
		"updated_at": now,
	})
	if updated.Error != nil {
		return nil, updated.Error
	}
	if updated.RowsAffected == 0 {
		var existing model.StorageOffloadJob
		err := db.Where("id = ?", id).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrOffloadJobNotFound
		}
		if err != nil {
			return nil, err
		}
		return nil, ErrOffloadJobNotPending
	}
	var job model.StorageOffloadJob
	if err := db.Where("id = ?", id).First(&job).Error; err != nil {
		return nil, err
	}
	return &job, nil
}
