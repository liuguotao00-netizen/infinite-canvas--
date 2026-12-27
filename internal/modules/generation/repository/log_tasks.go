package repository

import (
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
)

func (store *Store) APICallLogTasks(ids []string) ([]generationdto.Task, error) {
	if len(ids) == 0 {
		return []generationdto.Task{}, nil
	}
	db := store.DB()
	var err error
	var tasks []generationmodel.Task
	// 批量任务日志快照查询限制 1000 条，避免无界 IN 查询。
	err = db.Select("id", "user_id", "type", "status", "result_json", "media_stage", "protocol_binding_json").Where("id IN ?", ids).Limit(1000).Find(&tasks).Error
	return tasksToDTO(tasks), err
}
