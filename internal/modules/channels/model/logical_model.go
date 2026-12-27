package model

import (
	pricevalue "mfncanvas/internal/shared/pricing"
	"time"
)

// LogicalModel 前台逻辑模型持久化表模型（表 logical_models）。
type LogicalModel struct {
	ImagePricing *pricevalue.ImagePricing `json:"imagePricing,omitempty" gorm:"serializer:json;type:text"`
	ID           string                   `json:"id" gorm:"primaryKey;size:64"`
	Code         string                   `json:"code" gorm:"size:80;uniqueIndex:idx_logical_models_code,where:archived_at IS NULL"`
	Name         string                   `json:"name" gorm:"size:120"`
	Icon         string                   `json:"icon" gorm:"size:80"`
	Description  string                   `json:"description" gorm:"size:500"`
	Capability   string                   `json:"capability" gorm:"size:32;index"`
	Enabled      bool                     `json:"enabled" gorm:"index"`
	SortOrder    int                      `json:"sortOrder" gorm:"index"`
	// RevisionSequence 由数据库原子递增分配 revision 版本号。
	RevisionSequence int    `json:"-" gorm:"not null;default:0"`
	ActiveRevisionID string `json:"activeRevisionId" gorm:"size:64;index"`
	// SourceChannelModelID 标识由系统渠道模型自动投影的前台目录项。
	SourceChannelModelID                       string     `json:"sourceChannelModelId,omitempty" gorm:"size:64;index"`
	PricePolicy                                string     `json:"pricePolicy" gorm:"size:24;default:unified"`
	BillingMode                                string     `json:"billingMode" gorm:"size:32"`
	UnitPriceMicrocredits                      int64      `json:"unitPriceMicrocredits"`
	InputPriceMicrocredits                     int64      `json:"inputPriceMicrocredits"`
	OutputPriceMicrocredits                    int64      `json:"outputPriceMicrocredits"`
	CachedPriceMicrocredits                    int64      `json:"cachedPriceMicrocredits"`
	CacheWritePriceMicrocredits                int64      `json:"cacheWritePriceMicrocredits" gorm:"not null;default:0"`
	ReferenceVideoBilling                      bool       `json:"referenceVideoBilling" gorm:"not null;default:false"`
	ReferenceVideoUnitPriceMicrocredits        int64      `json:"referenceVideoUnitPriceMicrocredits" gorm:"not null;default:0"`
	ReferenceVideoOutputTokenPriceMicrocredits int64      `json:"referenceVideoOutputTokenPriceMicrocredits" gorm:"not null;default:0"`
	ArchivedAt                                 *time.Time `json:"-" gorm:"index"`
	CreatedAt                                  time.Time  `json:"createdAt"`
	UpdatedAt                                  time.Time  `json:"updatedAt"`
}

// LogicalModelRevision 固化一次可发布的前台能力合同（表 logical_model_revisions）。
type LogicalModelRevision struct {
	ID                 string    `json:"id" gorm:"primaryKey;size:64"`
	LogicalModelID     string    `json:"logicalModelId" gorm:"size:64;uniqueIndex:idx_logical_revision_version,priority:1"`
	Version            int       `json:"version" gorm:"uniqueIndex:idx_logical_revision_version,priority:2"`
	CapabilitySpecJSON string    `json:"-" gorm:"type:text"`
	DefaultOptionsJSON string    `json:"-" gorm:"type:text"`
	CreatedBy          string    `json:"createdBy" gorm:"size:64;index"`
	CreatedAt          time.Time `json:"createdAt"`
}

// LogicalModelRoute 供应线路：revision 下绑定渠道模型与权重（表 logical_model_routes）。
type LogicalModelRoute struct {
	ID                     string    `json:"id" gorm:"primaryKey;size:64"`
	LogicalModelRevisionID string    `json:"logicalModelRevisionId" gorm:"size:64;uniqueIndex:idx_logical_route_member,priority:1"`
	ChannelModelID         string    `json:"channelModelId" gorm:"size:64;index;uniqueIndex:idx_logical_route_member,priority:2"`
	Enabled                bool      `json:"enabled" gorm:"index"`
	Priority               int       `json:"priority" gorm:"index"`
	Weight                 int       `json:"weight"`
	CreatedAt              time.Time `json:"createdAt"`
	UpdatedAt              time.Time `json:"updatedAt"`
}
