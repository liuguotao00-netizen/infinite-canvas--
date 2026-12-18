package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"

	"github.com/google/uuid"
)

type CreativeWorkflowPayload struct {
	ID                       string          `json:"id"`
	OwnerUserID              string          `json:"ownerUserId,omitempty"`
	OwnerDisplayName         string          `json:"ownerDisplayName,omitempty"`
	Catalog                  string          `json:"catalog"`
	PublishStatus            string          `json:"publishStatus,omitempty"`
	PublishNote              string          `json:"publishNote,omitempty"`
	SubmittedAt              string          `json:"submittedAt,omitempty"`
	ReviewedAt               string          `json:"reviewedAt,omitempty"`
	PublishedWorkflowID      string          `json:"publishedWorkflowId,omitempty"`
	SourceWorkflowID         string          `json:"sourceWorkflowId,omitempty"`
	SourcePersonalWorkflowID string          `json:"sourcePersonalWorkflowId,omitempty"`
	Enabled                  bool            `json:"enabled"`
	Sort                     int             `json:"sort"`
	Name                     string          `json:"name"`
	Category                 string          `json:"category"`
	Description              string          `json:"description"`
	Data                     json.RawMessage `json:"data"`
	CreatedAt                string          `json:"createdAt"`
	UpdatedAt                string          `json:"updatedAt"`
	LastRunAt                string          `json:"lastRunAt,omitempty"`
	Editable                 bool            `json:"editable"`
}

type WorkflowAgentDraftRequest struct {
	Prompt      string   `json:"prompt"`
	Model       string   `json:"model"`
	ChannelID   string   `json:"channelId"`
	ChannelMode string   `json:"channelMode"`
	Protocol    string   `json:"protocol"`
	BaseURL     string   `json:"baseUrl"`
	APIKey      string   `json:"apiKey"`
	References  []string `json:"references"`
}

type WorkflowAgentDraftResponse struct {
	Draft    any      `json:"draft"`
	Warnings []string `json:"warnings"`
	Model    string   `json:"model"`
}

type WorkflowReviewRequest struct {
	Action string `json:"action"`
	Note   string `json:"note"`
}

func ListPublicCreativeWorkflows(catalog string) ([]CreativeWorkflowPayload, error) {
	catalog = strings.ToLower(strings.TrimSpace(catalog))
	var records []model.CreativeWorkflow
	var err error
	switch catalog {
	case model.WorkflowCatalogOfficial:
		records, err = repository.ListOfficialCreativeWorkflows()
	case model.WorkflowCatalogCommunity:
		records, err = repository.ListCommunityCreativeWorkflows()
	default:
		return nil, errors.New("无效的工作流分类")
	}
	if err != nil {
		return nil, err
	}
	return workflowPayloadsFromRecords(records, ""), nil
}

func ListCreativeWorkflows(ctx context.Context, catalog string) ([]CreativeWorkflowPayload, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return nil, errors.New(MsgLoginRequired)
	}
	catalog = strings.ToLower(strings.TrimSpace(catalog))
	if catalog == "" {
		catalog = model.WorkflowCatalogPersonal
	}
	var records []model.CreativeWorkflow
	var err error
	switch catalog {
	case model.WorkflowCatalogPersonal:
		records, err = repository.ListPersonalCreativeWorkflows(user.ID)
	default:
		return nil, errors.New("请使用公开接口浏览官方或社区工作流")
	}
	if err != nil {
		return nil, err
	}
	return workflowPayloadsFromRecords(records, user.ID), nil
}

func SaveCreativeWorkflow(ctx context.Context, payload CreativeWorkflowPayload) (CreativeWorkflowPayload, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return CreativeWorkflowPayload{}, errors.New(MsgLoginRequired)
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
			if record.Catalog != model.WorkflowCatalogPersonal || record.OwnerUserID != user.ID {
				return CreativeWorkflowPayload{}, errors.New("只能编辑自己的个人工作流")
			}
			if record.PublishStatus == model.WorkflowPublishPending {
				return CreativeWorkflowPayload{}, errors.New("审核中的工作流暂不可编辑")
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
		publishStatus = model.WorkflowPublishNone
	}
	record := model.CreativeWorkflow{
		ID:                  id,
		OwnerUserID:         user.ID,
		Catalog:             model.WorkflowCatalogPersonal,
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
		return CreativeWorkflowPayload{}, errors.New("请输入工作流名称")
	}
	if strings.TrimSpace(record.Data) == "" {
		record.Data = existing.Data
	}
	if strings.TrimSpace(record.Data) == "" {
		record.Data = "{}"
	}
	saved, err := repository.SaveCreativeWorkflow(record)
	if err != nil {
		return CreativeWorkflowPayload{}, err
	}
	return creativeWorkflowPayload(saved, user.ID), nil
}

func ForkCreativeWorkflow(ctx context.Context, id string) (CreativeWorkflowPayload, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return CreativeWorkflowPayload{}, errors.New(MsgLoginRequired)
	}
	source, found, err := repository.GetCreativeWorkflow(id)
	if err != nil {
		return CreativeWorkflowPayload{}, err
	}
	if !found {
		return CreativeWorkflowPayload{}, errors.New("工作流不存在")
	}
	if source.Catalog != model.WorkflowCatalogOfficial && source.Catalog != model.WorkflowCatalogCommunity {
		return CreativeWorkflowPayload{}, errors.New("只能复制官方或社区工作流")
	}
	if !source.Enabled {
		return CreativeWorkflowPayload{}, errors.New("该工作流已下架")
	}
	current := now()
	copyName := strings.TrimSpace(source.Name)
	if copyName == "" {
		copyName = "工作流副本"
	}
	record := model.CreativeWorkflow{
		ID:               uuid.NewString(),
		OwnerUserID:      user.ID,
		Catalog:          model.WorkflowCatalogPersonal,
		PublishStatus:    model.WorkflowPublishNone,
		SourceWorkflowID: source.ID,
		Enabled:          true,
		Name:             copyName,
		Category:         source.Category,
		Description:      source.Description,
		Data:             source.Data,
		CreatedAt:        current,
		UpdatedAt:        current,
	}
	saved, err := repository.SaveCreativeWorkflow(record)
	if err != nil {
		return CreativeWorkflowPayload{}, err
	}
	return creativeWorkflowPayload(saved, user.ID), nil
}

func SubmitCreativeWorkflow(ctx context.Context, id string) (CreativeWorkflowPayload, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return CreativeWorkflowPayload{}, errors.New(MsgLoginRequired)
	}
	record, found, err := repository.GetCreativeWorkflow(id)
	if err != nil {
		return CreativeWorkflowPayload{}, err
	}
	if !found {
		return CreativeWorkflowPayload{}, errors.New("工作流不存在")
	}
	if record.Catalog != model.WorkflowCatalogPersonal || record.OwnerUserID != user.ID {
		return CreativeWorkflowPayload{}, errors.New("只能提报自己的个人工作流")
	}
	if record.PublishStatus == model.WorkflowPublishPending {
		return CreativeWorkflowPayload{}, errors.New("该工作流已在审核中")
	}
	current := now()
	record.PublishStatus = model.WorkflowPublishPending
	record.PublishNote = ""
	record.SubmittedAt = current
	record.UpdatedAt = current
	saved, err := repository.SaveCreativeWorkflow(record)
	if err != nil {
		return CreativeWorkflowPayload{}, err
	}
	return creativeWorkflowPayload(saved, user.ID), nil
}

func DeleteCreativeWorkflow(ctx context.Context, id string) error {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return errors.New(MsgLoginRequired)
	}
	record, found, err := repository.GetCreativeWorkflow(id)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	if record.Catalog != model.WorkflowCatalogPersonal || record.OwnerUserID != user.ID {
		return errors.New("只能删除自己的个人工作流")
	}
	return repository.DeleteCreativeWorkflow(id)
}

func workflowPayloadsFromRecords(records []model.CreativeWorkflow, currentUserID string) []CreativeWorkflowPayload {
	displayNames := map[string]string{}
	result := make([]CreativeWorkflowPayload, 0, len(records))
	for _, record := range records {
		payload := creativeWorkflowPayload(record, currentUserID)
		if strings.TrimSpace(record.OwnerUserID) != "" {
			if name, ok := displayNames[record.OwnerUserID]; ok {
				payload.OwnerDisplayName = name
			} else if user, found, err := repository.GetUserByID(record.OwnerUserID); err == nil && found {
				name := strings.TrimSpace(user.Username)
				displayNames[record.OwnerUserID] = name
				payload.OwnerDisplayName = name
			}
		}
		result = append(result, payload)
	}
	return result
}

func creativeWorkflowPayload(record model.CreativeWorkflow, currentUserID string) CreativeWorkflowPayload {
	data := json.RawMessage(record.Data)
	if len(data) == 0 {
		data = json.RawMessage(`{}`)
	}
	catalog := strings.TrimSpace(record.Catalog)
	if catalog == "" {
		catalog = model.WorkflowCatalogPersonal
	}
	publishStatus := strings.TrimSpace(record.PublishStatus)
	if publishStatus == "" {
		publishStatus = model.WorkflowPublishNone
	}
	editable := false
	if record.Catalog == model.WorkflowCatalogPersonal && currentUserID != "" && record.OwnerUserID == currentUserID {
		editable = record.PublishStatus != model.WorkflowPublishPending
	}
	return CreativeWorkflowPayload{
		ID:                       record.ID,
		OwnerUserID:              record.OwnerUserID,
		OwnerDisplayName:         "",
		Catalog:                  catalog,
		PublishStatus:            publishStatus,
		PublishNote:              record.PublishNote,
		SubmittedAt:              record.SubmittedAt,
		ReviewedAt:               record.ReviewedAt,
		PublishedWorkflowID:      record.PublishedWorkflowID,
		SourceWorkflowID:         record.SourceWorkflowID,
		SourcePersonalWorkflowID: record.SourcePersonalWorkflowID,
		Enabled:                  record.Enabled,
		Sort:                     record.Sort,
		Name:                     record.Name,
		Category:                 record.Category,
		Description:              record.Description,
		Data:                     data,
		CreatedAt:                record.CreatedAt,
		UpdatedAt:                record.UpdatedAt,
		LastRunAt:                record.LastRunAt,
		Editable:                 editable,
	}
}

func cloneWorkflowSnapshot(source model.CreativeWorkflow) model.CreativeWorkflow {
	return model.CreativeWorkflow{
		Name:        source.Name,
		Category:    source.Category,
		Description: source.Description,
		Data:        source.Data,
		LastRunAt:   source.LastRunAt,
	}
}
