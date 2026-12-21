package application

import (
	"context"
	"encoding/json"
	"errors"
	canvassvc "mfncanvas/internal/modules/canvas/service"

	canvasrepository "mfncanvas/internal/modules/canvas/repository"

	gorm "gorm.io/gorm"

	"strings"
	"time"
)

func CurrentUserCanvasProjects(store *gorm.DB,
	ownerKey string,
) ([]json.RawMessage, error) {

	projects, err := canvasrepository.NewStore(store).ListUserCanvasProjects(ownerKey)
	if err != nil {
		return nil, err
	}
	return canvassvc.CanvasProjectData(projects), nil
}

func (projectsService CanvasProjects) DeleteCurrentUserCanvasProjects(
	ctx context.Context,
	projectIDs []string,
) error {
	ownerKey, err := projectsService.OwnerKey(ctx)
	if err != nil {
		return err
	}

	ids := make([]string, 0, len(projectIDs))
	for _, projectID := range projectIDs {
		if id := strings.TrimSpace(projectID); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return errors.New("画布项目参数无效")
	}
	if err := canvassvc.DeleteCanvasProjectsClearingLeases(projectsService.Store,
		ownerKey,
		ids,
		time.Now().UTC().Format(time.RFC3339Nano),
	); err != nil {
		return err
	}
	for _, id := range ids {
		projectsService.changed(ownerKey, id)
	}
	return nil
}
