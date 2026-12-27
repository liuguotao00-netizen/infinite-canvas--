package application

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	workflowsrepository "mfncanvas/internal/modules/workflows/repository"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	kernel "mfncanvas/internal/platform/kernel"
)

func (svc Service) ListPublicCreativeWorkflows(catalog string) ([]workflowssvc.CreativeWorkflowPayload, error) {
	store := svc.store
	catalog = strings.ToLower(strings.TrimSpace(catalog))
	var records []workflowsmodel.CreativeWorkflow
	var err error
	switch catalog {
	case workflowsmodel.WorkflowCatalogOfficial:
		records, err = workflowsrepository.NewStore(store).ListOfficialCreativeWorkflows()
	case workflowsmodel.WorkflowCatalogCommunity:
		records, err = workflowsrepository.NewStore(store).ListCommunityCreativeWorkflows()
	default:
		return nil, errors.New("无效的工作流分类")
	}
	if err != nil {
		return nil, err
	}
	return svc.workflowPayloadsFromRecords(store, records, ""), nil
}

func (svc Service) ListCreativeWorkflows(ctx context.Context, catalog string) ([]workflowssvc.CreativeWorkflowPayload, error) {
	store := svc.store.WithContext(ctx)
	user, ok := svc.currentUser(ctx)
	if !ok {
		return nil, errors.New(kernel.MsgLoginRequired)
	}
	catalog = strings.ToLower(strings.TrimSpace(catalog))
	if catalog == "" {
		catalog = workflowsmodel.WorkflowCatalogPersonal
	}
	var records []workflowsmodel.CreativeWorkflow
	var err error
	switch catalog {
	case workflowsmodel.WorkflowCatalogPersonal:
		records, err = workflowsrepository.NewStore(store).WithContext(ctx).ListPersonalCreativeWorkflows(user.ID)
	default:
		return nil, errors.New("请使用公开接口浏览官方或社区工作流")
	}
	if err != nil {
		return nil, err
	}
	return svc.workflowPayloadsFromRecords(store, records, user.ID), nil
}

func (svc Service) SaveCreativeWorkflow(ctx context.Context, payload workflowssvc.CreativeWorkflowPayload) (workflowssvc.CreativeWorkflowPayload, error) {
	store := svc.store.WithContext(ctx)
	repo := workflowsrepository.NewStore(store).WithContext(ctx)
	user, ok := svc.currentUser(ctx)
	if !ok {
		return workflowssvc.CreativeWorkflowPayload{}, errors.New(kernel.MsgLoginRequired)
	}
	current := kernel.Now()
	id := strings.TrimSpace(payload.ID)
	var existing workflowsmodel.CreativeWorkflow
	if id != "" {
		record, found, err := repo.GetCreativeWorkflow(id)
		if err != nil {
			return workflowssvc.CreativeWorkflowPayload{}, err
		}
		if found {
			if record.Catalog != workflowsmodel.WorkflowCatalogPersonal || record.OwnerUserID != user.ID {
				return workflowssvc.CreativeWorkflowPayload{}, errors.New("只能编辑自己的个人工作流")
			}
			if record.PublishStatus == workflowsmodel.WorkflowPublishPending {
				return workflowssvc.CreativeWorkflowPayload{}, errors.New("审核中的工作流暂不可编辑")
			}
			existing = record
		}
	}
	if id == "" {
		id = uuid.NewString()
	}
	createdAt := existing.CreatedAt
	if createdAt == "" {
		createdAt = current
	}
	publishStatus := existing.PublishStatus
	if publishStatus == "" {
		publishStatus = workflowsmodel.WorkflowPublishNone
	}
	record := workflowsmodel.CreativeWorkflow{
		ID:                  id,
		OwnerUserID:         user.ID,
		Catalog:             workflowsmodel.WorkflowCatalogPersonal,
		PublishStatus:       publishStatus,
		PublishNote:         existing.PublishNote,
		SubmittedAt:         existing.SubmittedAt,
		ReviewedAt:          existing.ReviewedAt,
		PublishedWorkflowID: existing.PublishedWorkflowID,
		SourceWorkflowID:    existing.SourceWorkflowID,
		Enabled:             true,
		Name:                strings.TrimSpace(payload.Name),
		Category:            strings.TrimSpace(payload.Category),
		Description:         strings.TrimSpace(payload.Description),
		Data:                string(payload.Data),
		CreatedAt:           createdAt,
		UpdatedAt:           current,
		LastRunAt:           strings.TrimSpace(payload.LastRunAt),
	}
	if record.LastRunAt == "" {
		record.LastRunAt = existing.LastRunAt
	}
	if record.Name == "" {
		return workflowssvc.CreativeWorkflowPayload{}, errors.New("请输入工作流名称")
	}
	if strings.TrimSpace(record.Data) == "" {
		record.Data = existing.Data
	}
	if strings.TrimSpace(record.Data) == "" {
		record.Data = "{}"
	}
	saved, err := repo.SaveCreativeWorkflow(record)
	if err != nil {
		return workflowssvc.CreativeWorkflowPayload{}, err
	}
	return workflowssvc.BuildCreativeWorkflowPayload(saved, user.ID), nil
}

func (svc Service) ForkCreativeWorkflow(ctx context.Context, id string) (workflowssvc.CreativeWorkflowPayload, error) {
	repo := workflowsrepository.NewStore(svc.store).WithContext(ctx)
	user, ok := svc.currentUser(ctx)
	if !ok {
		return workflowssvc.CreativeWorkflowPayload{}, errors.New(kernel.MsgLoginRequired)
	}
	source, found, err := repo.GetCreativeWorkflow(id)
	if err != nil {
		return workflowssvc.CreativeWorkflowPayload{}, err
	}
	if !found {
		return workflowssvc.CreativeWorkflowPayload{}, errors.New("工作流不存在")
	}
	if source.Catalog != workflowsmodel.WorkflowCatalogOfficial && source.Catalog != workflowsmodel.WorkflowCatalogCommunity {
		return workflowssvc.CreativeWorkflowPayload{}, errors.New("只能复制官方或社区工作流")
	}
	if !source.Enabled {
		return workflowssvc.CreativeWorkflowPayload{}, errors.New("该工作流已下架")
	}
	current := kernel.Now()
	copyName := strings.TrimSpace(source.Name)
	if copyName == "" {
		copyName = "工作流副本"
	}
	record := workflowsmodel.CreativeWorkflow{
		ID:               uuid.NewString(),
		OwnerUserID:      user.ID,
		Catalog:          workflowsmodel.WorkflowCatalogPersonal,
		PublishStatus:    workflowsmodel.WorkflowPublishNone,
		SourceWorkflowID: source.ID,
		Enabled:          true,
		Name:             copyName,
		Category:         source.Category,
		Description:      source.Description,
		Data:             source.Data,
		CreatedAt:        current,
		UpdatedAt:        current,
	}
	saved, err := repo.SaveCreativeWorkflow(record)
	if err != nil {
		return workflowssvc.CreativeWorkflowPayload{}, err
	}
	return workflowssvc.BuildCreativeWorkflowPayload(saved, user.ID), nil
}

func (svc Service) SubmitCreativeWorkflow(ctx context.Context, id string) (workflowssvc.CreativeWorkflowPayload, error) {
	repo := workflowsrepository.NewStore(svc.store).WithContext(ctx)
	user, ok := svc.currentUser(ctx)
	if !ok {
		return workflowssvc.CreativeWorkflowPayload{}, errors.New(kernel.MsgLoginRequired)
	}
	record, found, err := repo.GetCreativeWorkflow(id)
	if err != nil {
		return workflowssvc.CreativeWorkflowPayload{}, err
	}
	if !found {
		return workflowssvc.CreativeWorkflowPayload{}, errors.New("工作流不存在")
	}
	if record.Catalog != workflowsmodel.WorkflowCatalogPersonal || record.OwnerUserID != user.ID {
		return workflowssvc.CreativeWorkflowPayload{}, errors.New("只能提报自己的个人工作流")
	}
	if record.PublishStatus == workflowsmodel.WorkflowPublishPending {
		return workflowssvc.CreativeWorkflowPayload{}, errors.New("该工作流已在审核中")
	}
	current := kernel.Now()
	record.PublishStatus = workflowsmodel.WorkflowPublishPending
	record.PublishNote = ""
	record.SubmittedAt = current
	record.UpdatedAt = current
	saved, err := repo.SaveCreativeWorkflow(record)
	if err != nil {
		return workflowssvc.CreativeWorkflowPayload{}, err
	}
	return workflowssvc.BuildCreativeWorkflowPayload(saved, user.ID), nil
}

func (svc Service) DeleteCreativeWorkflow(ctx context.Context, id string) error {
	repo := workflowsrepository.NewStore(svc.store).WithContext(ctx)
	user, ok := svc.currentUser(ctx)
	if !ok {
		return errors.New(kernel.MsgLoginRequired)
	}
	record, found, err := repo.GetCreativeWorkflow(id)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	if record.Catalog != workflowsmodel.WorkflowCatalogPersonal || record.OwnerUserID != user.ID {
		return errors.New("只能删除自己的个人工作流")
	}
	return repo.DeleteCreativeWorkflow(id)
}

func (svc Service) workflowPayloadsFromRecords(store *gorm.DB, records []workflowsmodel.CreativeWorkflow, currentUserID string) []workflowssvc.CreativeWorkflowPayload {
	displayNames := map[string]string{}
	result := make([]workflowssvc.CreativeWorkflowPayload, 0, len(records))
	for _, record := range records {
		payload := workflowssvc.BuildCreativeWorkflowPayload(record, currentUserID)
		if strings.TrimSpace(record.OwnerUserID) != "" {
			if name, ok := displayNames[record.OwnerUserID]; ok {
				payload.OwnerDisplayName = name
			} else if svc.deps.UserDisplayNameByID != nil {
				if name, err := svc.deps.UserDisplayNameByID(store, record.OwnerUserID); err == nil {
					name = strings.TrimSpace(name)
					displayNames[record.OwnerUserID] = name
					payload.OwnerDisplayName = name
				}
			}
		}
		result = append(result, payload)
	}
	return result
}
