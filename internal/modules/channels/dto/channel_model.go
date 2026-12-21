package dto

import (
	"encoding/json"
	pricevalue "mfncanvas/internal/shared/pricing"
	"time"

	"gorm.io/gorm"
)

// ChannelModelTag 渠道模型标签（text + color）。
type ChannelModelTag struct {
	ID    string `json:"id,omitempty"`
	Text  string `json:"text"`
	Color string `json:"color"`
}

// ChannelModel 渠道内可执行模型（影策 channel_models 硬切真相源）。
type ChannelModel struct {
	ID                    string                  `json:"id" gorm:"primaryKey;size:64"`
	ChannelID             string                  `json:"channelId" gorm:"size:64;index;uniqueIndex:idx_channel_model_key,priority:1"`
	ModelKey              string                  `json:"modelKey" gorm:"size:120;uniqueIndex:idx_channel_model_key,priority:2"`
	ProviderModelKey      string                  `json:"providerModelKey" gorm:"size:120"`
	DisplayName           string                  `json:"displayName" gorm:"size:160"`
	ChannelLabel          string                  `json:"channelLabel" gorm:"size:80;not null;default:''"`
	Tags                  []ChannelModelTag       `json:"tags" gorm:"serializer:json;type:text"`
	Description           string                  `json:"description" gorm:"size:500;not null;default:''"`
	SortOrder             int                     `json:"sortOrder" gorm:"not null;default:0"`
	Icon                  string                  `json:"icon" gorm:"size:80"`
	Capability            string                  `json:"capability" gorm:"size:32;index"`
	Protocol              string                  `json:"protocol" gorm:"size:64;index"`
	ProtocolRelease       string                  `json:"protocolRelease,omitempty" gorm:"size:64"`
	Enabled               bool                    `json:"enabled" gorm:"index"`
	PriceConfigured       bool                    `json:"priceConfigured" gorm:"index"`
	PriceCurrency         string                  `json:"priceCurrency" gorm:"size:16;not null;default:credits"`
	BillingMode           string                  `json:"billingMode" gorm:"size:32"`
	PriceVersion          int64                   `json:"priceVersion"`
	CapabilityVersion     int64                   `json:"capabilityVersion"`
	CapabilityConfigJSON  string                  `json:"-" gorm:"type:text"`
	CapabilityConfig      json.RawMessage         `json:"capabilityConfig,omitempty" gorm:"-"`
	CatalogModelKey       string                  `json:"catalogModelKey" gorm:"size:120;not null;default:''"`
	ReferenceVideoBilling bool                    `json:"referenceVideoBilling" gorm:"not null;default:false"`
	CreatedAt             time.Time               `json:"createdAt"`
	UpdatedAt             time.Time               `json:"updatedAt"`
	DeletedAt             gorm.DeletedAt          `json:"-" gorm:"index"`
	PriceTiers            []ChannelModelPriceTier `json:"priceTiers,omitempty" gorm:"-"`
}

// ChannelModelPriceTier 渠道模型价格档（影策同构）。
type ChannelModelPriceTier struct {
	ImagePricing   *pricevalue.ImagePricing     `json:"imagePricing,omitempty" gorm:"serializer:json;type:text"`
	CostPricing    pricevalue.CreditCostPricing `json:"-" gorm:"embedded;embeddedPrefix:cost_"`
	ID             string                       `json:"id" gorm:"primaryKey;size:64"`
	ChannelModelID string                       `json:"channelModelId" gorm:"size:64;index;uniqueIndex:idx_channel_model_price_tier_active,priority:1,where:deleted_at IS NULL"`
	SelectorKey    string                       `json:"selectorKey" gorm:"size:500;not null;default:{};uniqueIndex:idx_channel_model_price_tier_active,priority:2,where:deleted_at IS NULL"`
	SelectorJSON   string                       `json:"-" gorm:"type:text;not null;default:{}"`
	Selector       map[string]string            `json:"selector,omitempty" gorm:"-"`
	Name           string                       `json:"name" gorm:"size:120"`
	// Resolution / VideoSeconds 仅为数据库占位列。规格只存在 SelectorJSON；保存时固定为 "*" / 0。
	Resolution                                 string                      `json:"resolution" gorm:"size:24;not null;default:*"`
	VideoSeconds                               int                         `json:"videoSeconds" gorm:"not null;default:0"`
	ProviderModelKey                           string                      `json:"providerModelKey,omitempty" gorm:"size:120"`
	BillingMode                                string                      `json:"billingMode" gorm:"size:32"`
	UnitPriceMicrocredits                      int64                       `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits                int64                       `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits               int64                       `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits               int64                       `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits           int64                       `json:"cacheWriteTokenPriceMicrocredits" gorm:"not null;default:0"`
	ReferenceVideoUnitPriceMicrocredits        int64                       `json:"referenceVideoUnitPriceMicrocredits" gorm:"not null;default:0"`
	ReferenceVideoOutputTokenPriceMicrocredits int64                       `json:"referenceVideoOutputTokenPriceMicrocredits" gorm:"not null;default:0"`
	TokenPriceRulesEnabled                     bool                        `json:"tokenPriceRulesEnabled" gorm:"not null;default:false"`
	TokenPriceRules                            []pricevalue.TokenPriceRule `json:"tokenPriceRules" gorm:"serializer:json;type:text;not null;default:'[]'"`
	PriceConfigured                            bool                        `json:"priceConfigured" gorm:"index"`
	Enabled                                    bool                        `json:"enabled" gorm:"index"`
	PriceVersion                               int64                       `json:"priceVersion"`
	SortOrder                                  int                         `json:"sortOrder"`
	CreatedAt                                  time.Time                   `json:"createdAt"`
	UpdatedAt                                  time.Time                   `json:"updatedAt"`
	DeletedAt                                  gorm.DeletedAt              `json:"-" gorm:"index"`
}
