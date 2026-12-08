package model

const (
	WorkflowCatalogOfficial  = "official"
	WorkflowCatalogCommunity = "community"
	WorkflowCatalogPersonal    = "personal"
)

const (
	WorkflowPublishNone     = "none"
	WorkflowPublishPending  = "pending"
	WorkflowPublishApproved = "approved"
	WorkflowPublishRejected = "rejected"
)

const (
	OfficialWorkflowEcommercePoster    = "official-ecommerce-poster"
	OfficialWorkflowXiaohongshuSeries  = "official-xiaohongshu-series"
)

// CreativeWorkflow 创意工作流模板。
type CreativeWorkflow struct {
	ID                        string `json:"id" gorm:"primaryKey"`
	OwnerUserID               string `json:"ownerUserId" gorm:"index"`
	Catalog                   string `json:"catalog" gorm:"index"` // official | community | personal
	PublishStatus             string `json:"publishStatus" gorm:"index"`
	PublishNote               string `json:"publishNote"`
	SubmittedAt               string `json:"submittedAt" gorm:"size:64"`
	ReviewedAt                string `json:"reviewedAt" gorm:"size:64"`
	PublishedWorkflowID       string `json:"publishedWorkflowId" gorm:"index"`
	SourceWorkflowID          string `json:"sourceWorkflowId" gorm:"index"`
	SourcePersonalWorkflowID  string `json:"sourcePersonalWorkflowId" gorm:"index"`
	Enabled                   bool   `json:"enabled" gorm:"index"`
	Sort                      int    `json:"sort"`
	Name                      string `json:"name" gorm:"index"`
	Category                  string `json:"category" gorm:"index"`
	Description               string `json:"description"`
	Data                      string `json:"data" gorm:"type:text"` // JSON: variables + config + mode
	CreatedAt                 string `json:"createdAt" gorm:"size:64"`
	UpdatedAt                 string `json:"updatedAt" gorm:"size:64"`
	LastRunAt                 string `json:"lastRunAt" gorm:"size:64"`
}