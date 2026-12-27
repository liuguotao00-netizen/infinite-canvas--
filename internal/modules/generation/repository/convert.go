package repository

import (
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
)

func tasksToDTO(rows []generationmodel.Task) []generationdto.Task {
	if rows == nil {
		return nil
	}
	out := make([]generationdto.Task, len(rows))
	for i := range rows {
		out[i] = generationdto.Task(rows[i])
	}
	return out
}

func taskTextDeltasToDTO(rows []generationmodel.TaskTextDelta) []generationdto.TaskTextDelta {
	if rows == nil {
		return nil
	}
	out := make([]generationdto.TaskTextDelta, len(rows))
	for i := range rows {
		out[i] = generationdto.TaskTextDelta(rows[i])
	}
	return out
}
