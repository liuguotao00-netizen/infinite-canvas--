package dto

import (
	taskstate "mfncanvas/internal/shared/taskstate"
	"time"
)

type TaskMetric struct {
	ID, UserID, Type, Model string
	Status                  taskstate.TaskStatus
	CreatedAt               time.Time
}
