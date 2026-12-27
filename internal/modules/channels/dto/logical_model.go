package dto

import (
	pricevalue "mfncanvas/internal/shared/pricing"
	"time"
)

// LogicalModel 前台逻辑模型（创作端目录项）DTO。
type LogicalModel struct {
	ImagePricing *pricevalue.ImagePricing `json:"imagePricing,omitempty"`
	ID           string                   `json:"id"`
	Code         string                   `json:"code"`
	Name         string                   `json:"name"`
	Icon         string                   `json:"icon"`
	Description  string                   `json:"description"`
	Capability   string                   `json:"capability"`
	Enabled      bool                     `json:"enabled"`
	SortOrder    int                      `json:"sortOrder"`
	// RevisionSequence 由数据库原子递增分配 revision 版本号。
	RevisionSequence int    `json:"-"`
	ActiveRevisionID string `json:"activeRevisionId"`
	// SourceChannelModelID 标识由系统渠道模型自动投影的前台目录项。
	SourceChannelModelID                       string     `json:"sourceChannelModelId,omitempty"`
	PricePolicy                                string     `json:"pricePolicy"`
	BillingMode                                string     `json:"billingMode"`
	UnitPriceMicrocredits                      int64      `json:"unitPriceMicrocredits"`
	InputPriceMicrocredits                     int64      `json:"inputPriceMicrocredits"`
	OutputPriceMicrocredits                    int64      `json:"outputPriceMicrocredits"`
	CachedPriceMicrocredits                    int64      `json:"cachedPriceMicrocredits"`
	CacheWritePriceMicrocredits                int64      `json:"cacheWritePriceMicrocredits"`
	ReferenceVideoBilling                      bool       `json:"referenceVideoBilling"`
	ReferenceVideoUnitPriceMicrocredits        int64      `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64      `json:"referenceVideoOutputTokenPriceMicrocredits"`
	ArchivedAt                                 *time.Time `json:"-"`
	CreatedAt                                  time.Time  `json:"createdAt"`
	UpdatedAt                                  time.Time  `json:"updatedAt"`
}

// LogicalModelRevision 固化一次可发布的前台能力合同 DTO。
type LogicalModelRevision struct {
	ID                 string    `json:"id"`
	LogicalModelID     string    `json:"logicalModelId"`
	Version            int       `json:"version"`
	CapabilitySpecJSON string    `json:"-"`
	DefaultOptionsJSON string    `json:"-"`
	CreatedBy          string    `json:"createdBy"`
	CreatedAt          time.Time `json:"createdAt"`
}

// LogicalModelRoute 供应线路：revision 下绑定渠道模型与权重 DTO。
type LogicalModelRoute struct {
	ID                     string    `json:"id"`
	LogicalModelRevisionID string    `json:"logicalModelRevisionId"`
	ChannelModelID         string    `json:"channelModelId"`
	Enabled                bool      `json:"enabled"`
	Priority               int       `json:"priority"`
	Weight                 int       `json:"weight"`
	CreatedAt              time.Time `json:"createdAt"`
	UpdatedAt              time.Time `json:"updatedAt"`
}
