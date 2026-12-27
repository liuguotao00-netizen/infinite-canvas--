package repository

import (
	"errors"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	kernel "mfncanvas/internal/platform/kernel"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ListResourceOffloadJobs 按状态分页列出 Resource 补传任务。
func (store *Store) ListResourceOffloadJobs(query kernel.Query) ([]storagedto.ResourceOffloadJob, int64, error) {
	db := store.DB()
	tx := db.Model(&storagemodel.ResourceOffloadJob{})
	if status := query.Status; status != "" {
		tx = tx.Where("status = ?", status)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []storagemodel.ResourceOffloadJob
	if err := tx.Order("created_at desc").Offset((query.Page - 1) * query.PageSize).Limit(query.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	items := make([]storagedto.ResourceOffloadJob, len(rows))
	for i := range rows {
		items[i] = storagedto.ResourceOffloadJob(rows[i])
	}
	return items, total, nil
}

// CancelResourceOffloadJob 仅当任务仍为 pending 时标记为 cancelled。
func (store *Store) CancelResourceOffloadJob(id string) (*storagedto.ResourceOffloadJob, error) {
	db := store.DB()
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, ErrOffloadJobNotFound
	}
	now := time.Now().UTC()
	updated := db.Model(&storagemodel.ResourceOffloadJob{}).Where("id = ? AND status = ?", id, storagedto.ResourceOffloadPending).Updates(map[string]any{
		"status":     storagedto.ResourceOffloadCancelled,
		"updated_at": now,
	})
	if updated.Error != nil {
		return nil, updated.Error
	}
	if updated.RowsAffected == 0 {
		var existing storagemodel.ResourceOffloadJob
		if err := db.Where("id = ?", id).First(&existing).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrOffloadJobNotFound
			}
			return nil, err
		}
		return nil, ErrOffloadJobNotPending
	}
	var row storagemodel.ResourceOffloadJob
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		return nil, err
	}
	job := storagedto.ResourceOffloadJob(row)
	return &job, nil
}
