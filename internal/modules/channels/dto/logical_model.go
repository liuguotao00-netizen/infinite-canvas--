package dto

import (
	pricevalue "mfncanvas/internal/shared/pricing"
	"time"
)

// LogicalModel 前台逻辑模型（创作端目录项）。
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
	SourceChannelModelID        string     `json:"sourceChannelModelId,omitempty" gorm:"size:64;index"`
	PricePolicy                 string     `json:"pricePolicy" gorm:"size:24;default:unified"`
	BillingMode                 string     `json:"billingMode" gorm:"size:32"`
	UnitPriceMicrocredits       int64      `json:"unitPriceMicrocredits"`
	InputPriceMicrocredits      int64      `json:"inputPriceMicrocredits"`
	OutputPriceMicrocredits     int64      `json:"outputPriceMicrocredits"`
	CachedPriceMicrocredits     int64      `json:"cachedPriceMicrocredits"`
	CacheWritePriceMicrocredits int64      `json:"cacheWritePriceMicrocredits" gorm:"not null;default:0"`
	ArchivedAt                  *time.Time `json:"-" gorm:"index"`
	CreatedAt                   time.Time  `json:"createdAt"`
	UpdatedAt                   time.Time  `json:"updatedAt"`
}

// LogicalModelRevision 固化一次可发布的前台能力合同。
type LogicalModelRevision struct {
	ID                 string    `json:"id" gorm:"primaryKey;size:64"`
	LogicalModelID     string    `json:"logicalModelId" gorm:"size:64;index;uniqueIndex:idx_logical_revision_version,priority:1"`
	Version            int       `json:"version" gorm:"uniqueIndex:idx_logical_revision_version,priority:2"`
	CapabilitySpecJSON string    `json:"-" gorm:"type:text"`
	DefaultOptionsJSON string    `json:"-" gorm:"type:text"`
	CreatedBy          string    `json:"createdBy" gorm:"size:64;index"`
	CreatedAt          time.Time `json:"createdAt"`
}

// LogicalModelRoute 供应线路：revision 下绑定渠道模型与权重。
type LogicalModelRoute struct {
	ID                     string    `json:"id" gorm:"primaryKey;size:64"`
	LogicalModelRevisionID string    `json:"logicalModelRevisionId" gorm:"size:64;index;uniqueIndex:idx_logical_route_member,priority:1"`
	ChannelModelID         string    `json:"channelModelId" gorm:"size:64;index;uniqueIndex:idx_logical_route_member,priority:2"`
	Enabled                bool      `json:"enabled" gorm:"index"`
	Priority               int       `json:"priority" gorm:"index"`
	Weight                 int       `json:"weight"`
	CreatedAt              time.Time `json:"createdAt"`
	UpdatedAt              time.Time `json:"updatedAt"`
}

// LogicalModelPriceSKU 统一定价模式下的独立售价 SKU（按 revision + selector 唯一）。
type LogicalModelPriceSKU struct {
	ID                           string            `json:"id" gorm:"primaryKey;size:64"`
	LogicalModelRevisionID       string            `json:"logicalModelRevisionId" gorm:"size:64;index;uniqueIndex:idx_logical_sku_active,priority:1,where:deleted_at IS NULL"`
	Code                         string            `json:"code" gorm:"size:80"`
	Name                         string            `json:"name" gorm:"size:160"`
	SelectorKey                  string            `json:"selectorKey" gorm:"size:500;not null;default:{};uniqueIndex:idx_logical_sku_active,priority:2,where:deleted_at IS NULL"`
	SelectorJSON                 string            `json:"-" gorm:"type:text;not null;default:{}"`
	Selector                     map[string]string `json:"selector,omitempty" gorm:"-"`
	BillingMode                  string            `json:"billingMode" gorm:"size:32"`
	UnitPriceMicrocredits        int64             `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits  int64             `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits int64             `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits int64             `json:"cachedTokenPriceMicrocredits"`
	Priority                     int               `json:"priority" gorm:"index"`
	Enabled                      bool              `json:"enabled" gorm:"index"`
	Version                      int               `json:"version"`
	CreatedAt                    time.Time         `json:"createdAt"`
	UpdatedAt                    time.Time         `json:"updatedAt"`
	DeletedAt                    *time.Time        `json:"-" gorm:"index"`
}
