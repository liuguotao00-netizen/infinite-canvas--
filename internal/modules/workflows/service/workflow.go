package service

import (
	"encoding/json"
	"strings"
	"time"

	workflowsmodel "mfncanvas/internal/modules/workflows/model"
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
	Prompt         string   `json:"prompt"`
	Model          string   `json:"model"`
	ChannelID      string   `json:"channelId"`
	ChannelMode    string   `json:"channelMode"`
	Protocol       string   `json:"protocol"`
	BaseURL        string   `json:"baseUrl"`
	APIKey         string   `json:"apiKey"`
	References     []string `json:"references"`
	IdempotencyKey string   `json:"idempotencyKey"`
}

type WorkflowAgentDraftResponse struct {
	Draft         any        `json:"draft,omitempty"`
	Warnings      []string   `json:"warnings"`
	Model         string     `json:"model"`
	DraftID       string     `json:"draftId,omitempty"`
	Status        string     `json:"status,omitempty"`
	CompletedAt   *time.Time `json:"completedAt,omitempty"`
	ExpiresAt     *time.Time `json:"expiresAt,omitempty"`
	BillingStatus string     `json:"billingStatus,omitempty"`
}

type WorkflowAgentDraftSummary struct {
	DraftID     string     `json:"draftId"`
	Status      string     `json:"status"`
	Model       string     `json:"model,omitempty"`
	Prompt      string     `json:"prompt,omitempty"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
}

type WorkflowAgentDraftList struct {
	Items []WorkflowAgentDraftSummary `json:"items"`
}

type WorkflowReviewRequest struct {
	Action string `json:"action"`
	Note   string `json:"note"`
}

func BuildCreativeWorkflowPayload(record workflowsmodel.CreativeWorkflow, currentUserID string) CreativeWorkflowPayload {
	data := json.RawMessage(record.Data)
	if len(data) == 0 {
		data = json.RawMessage(`{}`)
	}
	catalog := strings.TrimSpace(record.Catalog)
	if catalog == "" {
		catalog = workflowsmodel.WorkflowCatalogPersonal
	}
	publishStatus := strings.TrimSpace(record.PublishStatus)
	if publishStatus == "" {
		publishStatus = workflowsmodel.WorkflowPublishNone
	}
	editable := false
	if record.Catalog == workflowsmodel.WorkflowCatalogPersonal && currentUserID != "" && record.OwnerUserID == currentUserID {
		editable = record.PublishStatus != workflowsmodel.WorkflowPublishPending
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

func CloneWorkflowSnapshot(source workflowsmodel.CreativeWorkflow) workflowsmodel.CreativeWorkflow {
	return workflowsmodel.CreativeWorkflow{
		Name:        source.Name,
		Category:    source.Category,
		Description: source.Description,
		Data:        source.Data,
		LastRunAt:   source.LastRunAt,
	}
}
