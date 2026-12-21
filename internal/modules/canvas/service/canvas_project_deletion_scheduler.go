package service

import (
	"fmt"
	"log/slog"
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	"time"

	gorm "gorm.io/gorm"
)

const CanvasProjectCleanupCron = "0 3 * * *"

func CleanupExpiredCanvasProjects(store *gorm.DB) {
	if err := canvasrepository.NewStore(store).CleanupDeletedCanvasProjects(
		time.Now().UTC().
			Add(-7 * 24 * time.Hour).
			Format(time.RFC3339Nano),
	); err != nil {
		slog.Warn(fmt.Sprintf(
			"cleanup canvas projects failed err=%v",
			err,
		))
	}
}
