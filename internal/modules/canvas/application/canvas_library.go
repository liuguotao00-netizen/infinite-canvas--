package application

import (
	"context"
	"encoding/json"
	canvassvc "mfncanvas/internal/modules/canvas/service"

	canvasrepository "mfncanvas/internal/modules/canvas/repository"

	"errors"
	"time"

	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	"mfncanvas/internal/platform/kernel"
	"net/http"

	"strings"

	"gorm.io/gorm"
)

func (svc CanvasProjects) CurrentUserCanvasProjectsPage(ctx context.Context, page, pageSize int, search, sort string) (canvassvc.CanvasLibraryPage, error) {
	store := svc.Store
	ownerKey, err := svc.OwnerKey(ctx)
	if err != nil {
		return canvassvc.CanvasLibraryPage{}, err
	}
	if page < 1 {
		page = 1
	}
	if page > 1000000 {
		return canvassvc.CanvasLibraryPage{}, kernel.NewAppError(http.StatusBadRequest, "页码超出范围")
	}
	if pageSize < 1 {
		pageSize = 40
	}
	if pageSize > 50 {
		pageSize = 50
	}
	projects, total, err := canvasrepository.NewStore(store).ListUserCanvasProjectsPage(ownerKey, page, pageSize, search, sort)
	if err != nil {
		return canvassvc.CanvasLibraryPage{}, err
	}
	result := canvassvc.CanvasLibraryPage{
		Projects: make([]canvassvc.CanvasLibrarySummary, 0, len(projects)),
		Page:     page,
		PageSize: pageSize,
		Total:    total,
		HasMore:  int64(page)*int64(pageSize) < total,
	}
	for _, project := range projects {
		result.Projects = append(result.Projects, canvassvc.BuildCanvasLibrarySummary(project))
	}
	return result, nil
}

func (svc CanvasProjects) CurrentUserCanvasProject(ctx context.Context, canvasID string) (json.RawMessage, canvasmodel.CanvasProject, error) {
	store := svc.Store
	ownerKey, err := svc.OwnerKey(ctx)
	if err != nil {
		return nil, canvasmodel.CanvasProject{}, err
	}
	project, found, err := canvasrepository.NewStore(store).FindUserCanvasProject(ownerKey, strings.TrimSpace(canvasID))
	if err != nil {
		return nil, canvasmodel.CanvasProject{}, err
	}
	if !found || project.DeletedAt != "" {
		return nil, canvasmodel.CanvasProject{}, kernel.NewAppError(http.StatusNotFound, "画布不存在")
	}
	payload, err := canvassvc.CanvasProjectPayload(project)
	if err != nil {
		return nil, canvasmodel.CanvasProject{}, err
	}
	return payload, project, nil
}

// RenameCanvasProject 同步修改画布标题：保持 owner 隔离、写锁、revision CAS 与实时变更通知语义。
func (projectsService CanvasProjects) RenameCanvasProject(ctx context.Context, canvasID string, title string) (json.RawMessage, error) {
	store := projectsService.Store
	ownerKey, err := projectsService.OwnerKey(ctx)
	if err != nil {
		return nil, err
	}
	canvasID = strings.TrimSpace(canvasID)
	title = strings.TrimSpace(title)
	if canvasID == "" || len(canvasID) > 80 {
		return nil, kernel.NewAppError(http.StatusBadRequest, "画布项目参数无效")
	}
	if title == "" {
		return nil, kernel.NewAppError(http.StatusBadRequest, "画布名称不能为空")
	}
	if len([]rune(title)) > 240 {
		return nil, kernel.NewAppError(http.StatusBadRequest, "画布名称过长")
	}
	if err := projectsService.RequireWritable(ownerKey); err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	var payload json.RawMessage
	err = store.Transaction(func(tx *gorm.DB) error {
		if err := canvasrepository.LockCanvasMutation(tx, ownerKey, canvasID); err != nil {
			return err
		}
		existing, found, findErr := canvasrepository.NewStore(tx).FindUserCanvasProject(ownerKey, canvasID)
		if findErr != nil {
			return findErr
		}
		if !found || existing.DeletedAt != "" {
			return kernel.NewAppError(http.StatusNotFound, "画布不存在")
		}
		base, payloadErr := canvassvc.CanvasProjectPayload(existing)
		if payloadErr != nil {
			return payloadErr
		}
		fields := map[string]json.RawMessage{}
		if err := json.Unmarshal(base, &fields); err != nil {
			return err
		}
		titleRaw, err := json.Marshal(title)
		if err != nil {
			return err
		}
		fields["title"] = titleRaw
		fields["updatedAt"] = document.JSONRawValue(now)
		raw, err := json.Marshal(fields)
		if err != nil {
			return err
		}
		updated, err := canvassvc.CanvasProjectFromRaw(ownerKey, raw)
		if err != nil {
			return err
		}
		updated.CreatedAt = existing.CreatedAt
		updated.Revision = existing.Revision + 1
		if updated.Revision < 2 {
			updated.Revision = 2
		}
		if err := projectsService.admitSaveTx(tx, ownerKey, updated.ID, int64(len(updated.ProjectData)), false); err != nil {
			return err
		}
		saved, saveErr := canvasrepository.SaveUserCanvasProjectTx(tx, updated, existing.Revision)
		if saveErr != nil {
			return saveErr
		}
		payload, err = canvassvc.CanvasProjectPayload(saved)
		return err
	})
	if errors.Is(err, canvasrepository.ErrCanvasRevisionConflict) {
		currentRevision := int64(1)
		if latest, found, findErr := canvasrepository.NewStore(store).FindUserCanvasProject(ownerKey, canvasID); findErr == nil && found && latest.Revision > 0 {
			currentRevision = latest.Revision
		}
		return nil, canvassvc.CanvasConcurrentWrite("画布正在更新，请重试", currentRevision)
	}
	if err != nil {
		return nil, err
	}
	projectsService.changed(ownerKey, canvasID)
	return payload, nil
}

func (projectsService CanvasProjects) DeleteCurrentUserCanvasProject(ctx context.Context, canvasID string) error {
	ownerKey, err := projectsService.OwnerKey(ctx)
	if err != nil {
		return err
	}
	canvasID = strings.TrimSpace(canvasID)
	if canvasID == "" {
		return kernel.NewAppError(http.StatusBadRequest, "画布项目参数无效")
	}
	if err := canvassvc.DeleteCanvasProjectsClearingLeases(projectsService.Store, ownerKey, []string{canvasID}, canvassvc.CanvasDeletedAt()); err != nil {
		return err
	}
	projectsService.changed(ownerKey, canvasID)
	return nil
}
