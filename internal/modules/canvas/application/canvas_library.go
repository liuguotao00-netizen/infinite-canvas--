package application

import (
	"context"
	"encoding/json"
	canvassvc "mfncanvas/internal/modules/canvas/service"

	canvasrepository "mfncanvas/internal/modules/canvas/repository"

	"errors"
	"time"

	"mfncanvas/internal/modules/canvas/document"
	canvasdto "mfncanvas/internal/modules/canvas/dto"
	"mfncanvas/internal/platform/kernel"
	"net/http"

	"strings"

	"gorm.io/gorm"
)

func (svc CanvasDocumentService) CurrentUserCanvasProjectsPage(ctx context.Context, page, pageSize int, search, sort string) (canvassvc.CanvasLibraryPage, error) {
	store := svc.Store
	ownerKey, err := svc.OwnerKey(ctx)
	if err != nil {
		return canvassvc.CanvasLibraryPage{}, err
	}
	if page < 1 {
		page = 1
	}
	if page > 1000 {
		return canvassvc.CanvasLibraryPage{}, kernel.NewAppError(http.StatusBadRequest, "页码超出范围")
	}
	if pageSize < 1 {
		pageSize = 40
	}
	if pageSize > 50 {
		pageSize = 50
	}
	projects, total, err := canvasrepository.NewStore(store).WithContext(ctx).ListUserCanvasProjectsPage(ownerKey, page, pageSize, search, sort)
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

func (svc CanvasDocumentService) CurrentUserCanvasProject(ctx context.Context, canvasID string) (json.RawMessage, canvasdto.CanvasProject, error) {
	store := svc.Store
	ownerKey, err := svc.OwnerKey(ctx)
	if err != nil {
		return nil, canvasdto.CanvasProject{}, err
	}
	project, found, err := canvasrepository.NewStore(store).WithContext(ctx).FindUserCanvasProject(ownerKey, strings.TrimSpace(canvasID))
	if err != nil {
		return nil, canvasdto.CanvasProject{}, err
	}
	if !found {
		return nil, canvasdto.CanvasProject{}, kernel.NewAppError(http.StatusNotFound, "画布不存在")
	}
	payload, err := canvassvc.CanvasProjectPayload(project)
	if err != nil {
		return nil, canvasdto.CanvasProject{}, err
	}
	return payload, canvasdto.CanvasProject(project), nil
}

// CurrentUserCanvasProjectAccess 只校验当前用户仍拥有未删除的画布，不读取也不解析画布正文；
// 供周期性状态查询做轻量准入，避免每次都装载整份画布 JSON。
func (svc CanvasDocumentService) CurrentUserCanvasProjectAccess(ctx context.Context, canvasID string) error {
	ownerKey, err := svc.OwnerKey(ctx)
	if err != nil {
		return err
	}
	_, found, err := canvasrepository.NewStore(svc.Store).WithContext(ctx).FindUserCanvasProjectMeta(ownerKey, strings.TrimSpace(canvasID))
	if err != nil {
		return err
	}
	if !found {
		return kernel.NewAppError(http.StatusNotFound, "画布不存在")
	}
	return nil
}

// RenameCanvasProject 同步修改画布标题：保持 owner 隔离、写锁、revision CAS 与实时变更通知语义。
func (projectsService CanvasDocumentService) RenameCanvasProject(ctx context.Context, canvasID string, title string) (json.RawMessage, error) {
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
	if projectsService.RequireWritable != nil {
		if err := projectsService.RequireWritable(store.WithContext(ctx), ownerKey); err != nil {
			return nil, err
		}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	var payload json.RawMessage
	err = projectsService.withQuota(ownerKey, func() error {
		return store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := canvasrepository.LockCanvasOwnerTx(tx, ownerKey); err != nil {
				return err
			}
			if err := canvasrepository.LockCanvasMutation(tx, ownerKey, canvasID); err != nil {
				return err
			}
			if projectsService.RequireWritable != nil {
				if err := projectsService.RequireWritable(tx, ownerKey); err != nil {
					return err
				}
			}
			existing, found, findErr := canvasrepository.NewStore(tx).FindUserCanvasProject(ownerKey, canvasID)
			if findErr != nil {
				return findErr
			}
			if !found {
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
			delete(fields, "revision")
			delete(fields, "remoteContentHash")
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
	})
	if errors.Is(err, canvasrepository.ErrCanvasRevisionConflict) {
		currentRevision := int64(1)
		if latest, found, findErr := canvasrepository.NewStore(store).WithContext(ctx).FindUserCanvasProjectMeta(ownerKey, canvasID); findErr == nil && found && latest.Revision > 0 {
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
	return projectsService.deleteCanvasProjectsHard(ctx, ownerKey, []string{canvasID})
}

// deleteCanvasProjectsHard 是单删/批删画布的唯一立即物理硬删入口：
// 在 配额锁（WithQuota）→ 账号锁（LockCanvasOwnerTx）→ 画布行锁 顺序内原子完成
// 租约校验、Agent 活动检查与级联清理、画布与媒体版本/引用物理删除，以及无引用资源的即时释放与删除 outbox 投递；
// 事务提交后失效配额缓存并通知实时房间。
func (projectsService CanvasProjects) deleteCanvasProjectsHard(ctx context.Context, ownerKey string, ids []string) error {
	guard := projectsService.agentDeletionGuard(ctx, ownerKey, ids)
	releasedResources := false
	if err := projectsService.withQuota(ownerKey, func() error {
		var err error
		releasedResources, err = canvassvc.DeleteCanvasProjectsClearingLeases(
			projectsService.Store.WithContext(ctx),
			ownerKey,
			ids,
			guard,
			projectsService.ReleaseStorageResources,
		)
		return err
	}); err != nil {
		return err
	}
	if releasedResources && projectsService.AfterStorageResourcesReleased != nil {
		projectsService.AfterStorageResourcesReleased(ownerKey)
	}
	for _, id := range ids {
		projectsService.changed(ownerKey, id)
	}
	return nil
}

// agentDeletionGuard 在删除画布事务通过编辑租约校验后执行：先复核活跃 Agent 活动（命中返回 canvas_agent_busy），
// 全部空闲后才执行破坏性 Agent 数据清理，避免存在活跃编辑租约时白白删除 Agent 表。
func (projectsService CanvasProjects) agentDeletionGuard(ctx context.Context, ownerKey string, canvasIDs []string) func(tx *gorm.DB) error {
	if projectsService.AgentBusy == nil && projectsService.AgentPurge == nil {
		return nil
	}
	return func(tx *gorm.DB) error {
		if projectsService.AgentBusy == nil && projectsService.AgentPurge != nil {
			// 已装配清理能力但缺少活动查询时不能把未知占用当作空闲。
			return kernel.NewAppError(http.StatusServiceUnavailable, "Agent 活动状态暂不可用，禁止删除画布")
		}
		if projectsService.AgentBusy != nil {
			activity, err := projectsService.AgentBusy(tx, ownerKey, canvasIDs)
			if err != nil {
				return err
			}
			for _, canvasID := range canvasIDs {
				if item, ok := activity[canvasID]; ok {
					return canvassvc.CanvasAgentBusyError(canvasID, item)
				}
			}
			for canvasID, item := range activity {
				return canvassvc.CanvasAgentBusyError(canvasID, item)
			}
		}
		if projectsService.AgentPurge != nil {
			return projectsService.AgentPurge(ctx, tx, ownerKey, canvasIDs)
		}
		return nil
	}
}
