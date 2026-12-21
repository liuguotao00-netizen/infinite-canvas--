package repository

import (
	generationdto "mfncanvas/internal/modules/generation/dto"

	taskstate "mfncanvas/internal/shared/taskstate"

	"gorm.io/gorm"
)

func ActiveLogicalModelTasks(tx *gorm.DB, id string) (int64, error) {
	var activeTasks int64
	if err := tx.Model(&generationdto.Task{}).
		Where("logical_model_id = ? AND status IN ?", id, []taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning}).
		Count(&activeTasks).Error; err != nil {
		return 0, err
	}
	return activeTasks, nil
}
