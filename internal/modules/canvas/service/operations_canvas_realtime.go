package service

import (
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	"mfncanvas/internal/platform/kernel"
	"net/http"

	gorm "gorm.io/gorm"
)

func CanvasProjectExists(store *gorm.DB, ownerKey, canvasID string) error {
	project, found, err := canvasrepository.NewStore(store).FindUserCanvasProject(ownerKey, canvasID)
	if err != nil {
		return err
	}
	if !found || project.DeletedAt != "" {
		return kernel.NewAppError(http.StatusNotFound, "画布不存在或无权访问")
	}
	return nil
}
