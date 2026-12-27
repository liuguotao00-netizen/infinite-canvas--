package repository

import (
	generationmodel "mfncanvas/internal/modules/generation/model"

	taskstate "mfncanvas/internal/shared/taskstate"

	"gorm.io/gorm"
)

func ActiveChannelModelTasks(tx *gorm.DB, ids []string) (int64, error) {
	var taskRefs int64
	if err := tx.Model(&generationmodel.Task{}).
		Where("channel_model_id IN ? AND status IN ?", ids, []taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning}).
		Count(&taskRefs).Error; err != nil {
		return 0, err
	}
	return taskRefs, nil
}
