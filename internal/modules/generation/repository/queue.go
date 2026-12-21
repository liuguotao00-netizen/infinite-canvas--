package repository

import (
	generationdto "mfncanvas/internal/modules/generation/dto"

	taskstate "mfncanvas/internal/shared/taskstate"
)

func (store *Store) CurrentQueuedTaskCount() (int64, error) {
	db := store.DB()
	var err error
	var total int64
	err = db.Model(&generationdto.Task{}).Where("status = ?", taskstate.TaskStatusQueued).Count(&total).Error
	return total, err
}
