package application

import (
	canvassvc "mfncanvas/internal/modules/canvas/service"

	"gorm.io/gorm"
)

func (svc CanvasProjects) SharedResourceOwner(token, resourceID string) (string, error) {
	store := svc.Store
	share, project, err := canvassvc.SharedCanvasProject(store, token)
	if err != nil {
		return "", err
	}
	_, allowed, err := canvassvc.PublicCanvasProject(project, token)
	if err != nil {
		return "", err
	}
	if !allowed[resourceID] {
		return "", gorm.ErrRecordNotFound
	}
	return share.OwnerKey, nil
}
