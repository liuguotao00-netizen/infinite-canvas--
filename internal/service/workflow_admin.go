package service

import (
	"context"
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"

	"github.com/google/uuid"
)

func ListAdminCreativeWorkflows(catalog string) ([]CreativeWorkflowPayload, error) {
	records, err := repository.ListAdminCreativeWorkflows(catalog)
	if err != nil {
		return nil, err
	}
	return workflowPayloadsFromRecords(records, ""), nil
}

func SaveAdminCreativeWorkflow(ctx context.Context, payload CreativeWorkflowPayload) (CreativeWorkflowPayload, error) {
	catalog := strings.ToLower(strings.TrimSpace(payload.Catalog))
	if catalog != model.WorkflowCatalogOfficial && catalog != model.WorkflowCatalogCommunity {
		return CreativeWorkflowPayload{}, errors.New("管理员仅可维护官方或社区工作流")
	}
	current := now()
	id := strings.TrimSpace(payload.ID)
	var existing model.CreativeWorkflow
	if id != "" {
		record, found, err := repository.GetCreativeWorkflow(id)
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
	record := model.CreativeWorkflow{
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
	if catalog == model.WorkflowCatalogOfficial {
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
	saved, err := repository.SaveCreativeWorkflow(record)
	if err != nil {
		return CreativeWorkflowPayload{}, err
	}
	return creativeWorkflowPayload(saved, ""), nil
}

func DeleteAdminCreativeWorkflow(id string) error {
	record, found, err := repository.GetCreativeWorkflow(id)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	if record.Catalog != model.WorkflowCatalogOfficial && record.Catalog != model.WorkflowCatalogCommunity {
		return errors.New("只能删除官方或社区工作流")
	}
	return repository.DeleteCreativeWorkflow(id)
}

func ReviewCreativeWorkflowSubmission(ctx context.Context, personalID string, request WorkflowReviewRequest) (CreativeWorkflowPayload, error) {
	action := strings.ToLower(strings.TrimSpace(request.Action))
	personal, found, err := repository.GetCreativeWorkflow(personalID)
	if err != nil {
		return CreativeWorkflowPayload{}, err
	}
	if !found {
		return CreativeWorkflowPayload{}, errors.New("工作流不存在")
	}
	if personal.Catalog != model.WorkflowCatalogPersonal || personal.PublishStatus != model.WorkflowPublishPending {
		return CreativeWorkflowPayload{}, errors.New("该记录不在待审核状态")
	}
	current := now()
	switch action {
	case "reject":
		personal.PublishStatus = model.WorkflowPublishRejected
		personal.PublishNote = strings.TrimSpace(request.Note)
		personal.ReviewedAt = current
		personal.UpdatedAt = current
		saved, err := repository.SaveCreativeWorkflow(personal)
		if err != nil {
			return CreativeWorkflowPayload{}, err
		}
		return creativeWorkflowPayload(saved, ""), nil
	case "approve":
		snapshot := cloneWorkflowSnapshot(personal)
		var community model.CreativeWorkflow
		if strings.TrimSpace(personal.PublishedWorkflowID) != "" {
			existing, ok, err := repository.GetCreativeWorkflow(personal.PublishedWorkflowID)
			if err != nil {
				return CreativeWorkflowPayload{}, err
			}
			if !ok || existing.Catalog != model.WorkflowCatalogCommunity {
				return CreativeWorkflowPayload{}, errors.New("关联的社区工作流不存在")
			}
			community = existing
		} else {
			community = model.CreativeWorkflow{
				ID:          uuid.NewString(),
				Catalog:     model.WorkflowCatalogCommunity,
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
		if _, err := repository.SaveCreativeWorkflow(community); err != nil {
			return CreativeWorkflowPayload{}, err
		}
		personal.PublishedWorkflowID = community.ID
		personal.PublishStatus = model.WorkflowPublishApproved
		personal.PublishNote = ""
		personal.ReviewedAt = current
		personal.UpdatedAt = current
		saved, err := repository.SaveCreativeWorkflow(personal)
		if err != nil {
			return CreativeWorkflowPayload{}, err
		}
		return creativeWorkflowPayload(saved, ""), nil
	default:
		return CreativeWorkflowPayload{}, errors.New("无效的审核操作")
	}
}
