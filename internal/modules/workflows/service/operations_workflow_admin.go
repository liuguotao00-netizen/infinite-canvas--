package service

import (
	"context"
	"errors"
	kernel "mfncanvas/internal/platform/kernel"

	gorm "gorm.io/gorm"

	workflowsrepository "mfncanvas/internal/modules/workflows/repository"

	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	"strings"

	"github.com/google/uuid"
)

func SaveAdminCreativeWorkflow(store *gorm.DB, ctx context.Context, payload CreativeWorkflowPayload) (CreativeWorkflowPayload, error) {
	catalog := strings.ToLower(strings.TrimSpace(payload.Catalog))
	if catalog != workflowsmodel.WorkflowCatalogOfficial && catalog != workflowsmodel.WorkflowCatalogCommunity {
		return CreativeWorkflowPayload{}, errors.New("管理员仅可维护官方或社区工作流")
	}
	current := kernel.Now()
	id := strings.TrimSpace(payload.ID)
	var existing workflowsmodel.CreativeWorkflow
	if id != "" {
		record, found, err := workflowsrepository.NewStore(store).GetCreativeWorkflow(id)
		if err != nil {
			return CreativeWorkflowPayload{}, err
		}
		if found {
			if record.Catalog != catalog {
				return CreativeWorkflowPayload{}, errors.New("不能变更工作流目录类型")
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
	record := workflowsmodel.CreativeWorkflow{
		ID:                       id,
		OwnerUserID:              strings.TrimSpace(existing.OwnerUserID),
		Catalog:                  catalog,
		PublishStatus:            existing.PublishStatus,
		PublishNote:              existing.PublishNote,
		SubmittedAt:              existing.SubmittedAt,
		ReviewedAt:               existing.ReviewedAt,
		PublishedWorkflowID:      existing.PublishedWorkflowID,
		SourceWorkflowID:         existing.SourceWorkflowID,
		SourcePersonalWorkflowID: existing.SourcePersonalWorkflowID,
		Enabled:                  payload.Enabled,
		Sort:                     payload.Sort,
		Name:                     strings.TrimSpace(payload.Name),
		Category:                 strings.TrimSpace(payload.Category),
		Description:              strings.TrimSpace(payload.Description),
		Data:                     string(payload.Data),
		CreatedAt:                createdAt,
		UpdatedAt:                current,
		LastRunAt:                existing.LastRunAt,
	}
	if catalog == workflowsmodel.WorkflowCatalogOfficial {
		record.OwnerUserID = ""
		record.SourcePersonalWorkflowID = ""
	}
	if record.Name == "" {
		return CreativeWorkflowPayload{}, errors.New("请输入工作流名称")
	}
	if strings.TrimSpace(record.Data) == "" {
		if strings.TrimSpace(existing.Data) != "" {
			record.Data = existing.Data
		} else {
			record.Data = "{}"
		}
	}
	saved, err := workflowsrepository.NewStore(store).SaveCreativeWorkflow(record)
	if err != nil {
		return CreativeWorkflowPayload{}, err
	}
	return BuildCreativeWorkflowPayload(saved, ""), nil
}

func DeleteAdminCreativeWorkflow(store *gorm.DB, id string) error {
	record, found, err := workflowsrepository.NewStore(store).GetCreativeWorkflow(id)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	if record.Catalog != workflowsmodel.WorkflowCatalogOfficial && record.Catalog != workflowsmodel.WorkflowCatalogCommunity {
		return errors.New("只能删除官方或社区工作流")
	}
	return workflowsrepository.NewStore(store).DeleteCreativeWorkflow(id)
}

func ReviewCreativeWorkflowSubmission(store *gorm.DB, ctx context.Context, personalID string, request WorkflowReviewRequest) (CreativeWorkflowPayload, error) {
	action := strings.ToLower(strings.TrimSpace(request.Action))
	personal, found, err := workflowsrepository.NewStore(store).GetCreativeWorkflow(personalID)
	if err != nil {
		return CreativeWorkflowPayload{}, err
	}
	if !found {
		return CreativeWorkflowPayload{}, errors.New("工作流不存在")
	}
	if personal.Catalog != workflowsmodel.WorkflowCatalogPersonal || personal.PublishStatus != workflowsmodel.WorkflowPublishPending {
		return CreativeWorkflowPayload{}, errors.New("该记录不在待审核状态")
	}
	current := kernel.Now()
	switch action {
	case "reject":
		personal.PublishStatus = workflowsmodel.WorkflowPublishRejected
		personal.PublishNote = strings.TrimSpace(request.Note)
		personal.ReviewedAt = current
		personal.UpdatedAt = current
		saved, err := workflowsrepository.NewStore(store).SaveCreativeWorkflow(personal)
		if err != nil {
			return CreativeWorkflowPayload{}, err
		}
		return BuildCreativeWorkflowPayload(saved, ""), nil
	case "approve":
		snapshot := CloneWorkflowSnapshot(personal)
		var community workflowsmodel.CreativeWorkflow
		if strings.TrimSpace(personal.PublishedWorkflowID) != "" {
			existing, ok, err := workflowsrepository.NewStore(store).GetCreativeWorkflow(personal.PublishedWorkflowID)
			if err != nil {
				return CreativeWorkflowPayload{}, err
			}
			if !ok || existing.Catalog != workflowsmodel.WorkflowCatalogCommunity {
				return CreativeWorkflowPayload{}, errors.New("关联的社区工作流不存在")
			}
			community = existing
		} else {
			community = workflowsmodel.CreativeWorkflow{
				ID:          uuid.NewString(),
				Catalog:     workflowsmodel.WorkflowCatalogCommunity,
				Enabled:     true,
				OwnerUserID: personal.OwnerUserID,
				CreatedAt:   current,
			}
		}
		community.Name = snapshot.Name
		community.Category = snapshot.Category
		community.Description = snapshot.Description
		community.Data = snapshot.Data
		community.LastRunAt = snapshot.LastRunAt
		community.SourcePersonalWorkflowID = personal.ID
		community.OwnerUserID = personal.OwnerUserID
		community.UpdatedAt = current
		if community.CreatedAt == "" {
			community.CreatedAt = current
		}
		if _, err := workflowsrepository.NewStore(store).SaveCreativeWorkflow(community); err != nil {
			return CreativeWorkflowPayload{}, err
		}
		personal.PublishedWorkflowID = community.ID
		personal.PublishStatus = workflowsmodel.WorkflowPublishApproved
		personal.PublishNote = ""
		personal.ReviewedAt = current
		personal.UpdatedAt = current
		saved, err := workflowsrepository.NewStore(store).SaveCreativeWorkflow(personal)
		if err != nil {
			return CreativeWorkflowPayload{}, err
		}
		return BuildCreativeWorkflowPayload(saved, ""), nil
	default:
		return CreativeWorkflowPayload{}, errors.New("无效的审核操作")
	}
}
