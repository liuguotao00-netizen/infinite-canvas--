package workflows

import (
	sql "database/sql"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	mediaconfig "mfncanvas/internal/shared/mediaconfig"
	time "time"
)

type ComfyBridge struct {
	ID               string     `json:"id"`
	OwnerScope       string     `json:"ownerScope"`
	OwnerID          string     `json:"ownerId"`
	Name             string     `json:"name"`
	TokenHash        string     `json:"-"`
	Enabled          bool       `json:"enabled"`
	LastSeenAt       *time.Time `json:"lastSeenAt,omitempty"`
	CapabilitiesJSON string     `json:"-"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

type WorkflowEntry struct {
	Provider      string                             `json:"provider"`
	Kind          string                             `json:"kind"`
	WorkflowID    string                             `json:"workflowId"`
	Title         string                             `json:"title"`
	Capability    string                             `json:"capability"`
	Enabled       bool                               `json:"enabled"`
	Fields        []settingsdto.WorkflowFieldMapping `json:"fields"`
	WorkflowJSON  map[string]any                     `json:"workflowJson,omitempty"`
	WorkflowGraph map[string]any                     `json:"workflowGraph,omitempty"`
}

type ModelChannel struct {
	ID                  string                               `json:"id"`
	APIFormat           string                               `json:"apiFormat,omitempty"`
	Name                string                               `json:"name"`
	BaseURL             string                               `json:"baseUrl"`
	APIKey              string                               `json:"apiKey"`
	Models              []string                             `json:"models"`
	InventoryModelCount int                                  `json:"inventoryModelCount,omitempty"`
	EnabledModelCount   int                                  `json:"enabledModelCount,omitempty"`
	Timeout             int                                  `json:"timeout"`
	Enabled             bool                                 `json:"enabled"`
	Remark              string                               `json:"remark"`
	UploadAPIKey        string                               `json:"uploadApiKey,omitempty"`
	BridgeID            string                               `json:"bridgeId,omitempty"`
	ModelCapabilities   map[string]string                    `json:"-"`
	RetiredModelsJSON   string                               `json:"-"`
	MediaTransport      *mediaconfig.ReferenceMediaTransport `json:"mediaTransport,omitempty"`
	RetiredModels       []string                             `json:"retiredModels,omitempty"`
	SortOrder           int                                  `json:"sortOrder"`
	CreatedAt           time.Time                            `json:"createdAt"`
	UpdatedAt           time.Time                            `json:"updatedAt"`
	DeletedAt           sql.NullTime                         `json:"-"`
}
