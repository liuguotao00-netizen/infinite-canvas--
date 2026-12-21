package service

import (
	"log/slog"

	gorm "gorm.io/gorm"

	generationrepository "mfncanvas/internal/modules/generation/repository"

	"errors"
	"fmt"
	generationdto "mfncanvas/internal/modules/generation/dto"

	"time"
)

func HandleAlreadyCancelled(task generationdto.Task) error {
	slog.Warn(fmt.Sprintf("task already cancelled id=%s", task.ID))
	return nil
}

func MarkTerminalState(store *gorm.DB, task *generationdto.Task) error {
	if task == nil {
		return errors.New("缺少任务")
	}
	completedAt := time.Now()
	task.CompletedAt = &completedAt
	updated, err := generationrepository.NewStore(store).UpdateTaskTerminalDiagnostic(task, completedAt)
	if err != nil {
		return fmt.Errorf("写入任务终态失败：%w", err)
	}
	if !updated {
		return generationrepository.ErrTaskStateConflict
	}
	return nil
}
