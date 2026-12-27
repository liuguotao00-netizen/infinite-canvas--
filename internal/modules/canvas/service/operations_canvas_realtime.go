package service

import (
	"net/http"

	gorm "gorm.io/gorm"

	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	"mfncanvas/internal/platform/kernel"
)

func CanvasProjectExists(store *gorm.DB, ownerKey, canvasID string) error {
	_, found, err := canvasrepository.NewStore(store).FindUserCanvasProjectMeta(ownerKey, canvasID)
	if err != nil {
		return err
	}
	if !found {
		return kernel.NewAppError(http.StatusNotFound, "画布不存在或无权访问")
	}
	return nil
}
