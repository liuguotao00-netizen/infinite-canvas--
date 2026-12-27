package repository

import (
	storagemodel "mfncanvas/internal/modules/storage/model"
)

// StorageJobBacklogCounts 返回后台存储任务按 kind/status 聚合的积压数量，供指标刷新。
func (store *Store) StorageJobBacklogCounts() (map[string]map[string]int64, error) {
	db := store.DB()
	result := map[string]map[string]int64{
		"deletion": {},
		"offload":  {},
	}
	var deletionRows []struct {
		Status string
		Count  int64
	}
	if err := db.Model(&storagemodel.ResourceDeletionJob{}).
		Select("status, count(*) as count").
		Group("status").Scan(&deletionRows).Error; err != nil {
		return nil, err
	}
	for _, row := range deletionRows {
		result["deletion"][row.Status] = row.Count
	}
	var offloadRows []struct {
		Status string
		Count  int64
	}
	if err := db.Model(&storagemodel.ResourceOffloadJob{}).
		Select("status, count(*) as count").
		Group("status").Scan(&offloadRows).Error; err != nil {
		return nil, err
	}
	for _, row := range offloadRows {
		result["offload"][row.Status] = row.Count
	}
	return result, nil
}
