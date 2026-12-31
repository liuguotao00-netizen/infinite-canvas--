package model

import (
	mediaconfig "mfncanvas/internal/shared/mediaconfig"
	"time"

	"gorm.io/gorm"
)

// ModelChannel 系统渠道持久化表模型（表 model_channels）。
// API Key 已单轨硬切至 channel_api_keys 唯一权威子表，本表不再持有 api_key 列。
type ModelChannel struct {
	ID                  string                               `json:"id" gorm:"primaryKey;size:64"`
	APIFormat           string                               `json:"apiFormat,omitempty" gorm:"size:24"`
	Name                string                               `json:"name" gorm:"size:160"`
	BaseURL             string                               `json:"baseUrl" gorm:"size:512"`
	KeySelectionMode    string                               `json:"keySelectionMode" gorm:"size:24;not null;default:'round_robin'"`
	Models              []string                             `json:"models" gorm:"serializer:json;type:text"`
	InventoryModelCount int                                  `json:"inventoryModelCount,omitempty" gorm:"-"`
	EnabledModelCount   int                                  `json:"enabledModelCount,omitempty" gorm:"-"`
	Timeout             int                                  `json:"timeout"`
	Enabled             bool                                 `json:"enabled" gorm:"index"`
	Remark              string                               `json:"remark" gorm:"size:500"`
	UploadAPIKey        string                               `json:"uploadApiKey,omitempty" gorm:"type:text"`
	BridgeID            string                               `json:"bridgeId,omitempty" gorm:"size:64"`
	ModelCapabilities   map[string]string                    `json:"-" gorm:"-"`
	MediaTransport      *mediaconfig.ReferenceMediaTransport `json:"mediaTransport,omitempty" gorm:"-"`
	MediaTransportJSON  string                               `json:"-" gorm:"type:text"`
	SortOrder           int                                  `json:"sortOrder" gorm:"not null;default:0"`
	CreatedAt           time.Time                            `json:"createdAt"`
	UpdatedAt           time.Time                            `json:"updatedAt"`
	DeletedAt           gorm.DeletedAt                       `json:"-" gorm:"index"`
}
