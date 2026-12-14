package model

import (
	"encoding/json"
	"time"

	"gorm.io/gorm"
)

// ChannelModelTag 扩展位，对齐影策 tags JSON。
type ChannelModelTag struct {
	ID    string `json:"id,omitempty"`
	Label string `json:"label,omitempty"`
}

// ChannelModel 渠道内可执行模型（影策 channel_models 硬切真相源）。
type ChannelModel struct {
	ID                   string           `json:"id" gorm:"primaryKey;size:36"`
	ChannelID            string           `json:"channelId" gorm:"size:36;index;uniqueIndex:idx_channel_model_key,priority:1"`
	ModelKey             string           `json:"modelKey" gorm:"size:120;uniqueIndex:idx_channel_model_key,priority:2"`
	ProviderModelKey     string           `json:"providerModelKey" gorm:"size:120"`
	DisplayName          string           `json:"displayName" gorm:"size:160"`
	ChannelLabel         string           `json:"channelLabel" gorm:"size:80;not null;default:''"`
	Tags                 []ChannelModelTag `json:"tags" gorm:"serializer:json;type:text"`
	Description          string           `json:"description" gorm:"size:500;not null;default:''"`
	SortOrder            int              `json:"sortOrder" gorm:"not null;default:0"`
	Icon                 string           `json:"icon" gorm:"size:80"`
	Capability           string           `json:"capability" gorm:"size:32;index"`
	Protocol             string           `json:"protocol" gorm:"size:64;index"`
	ProtocolRelease      string           `json:"protocolRelease,omitempty" gorm:"size:64"`
	Enabled              bool             `json:"enabled" gorm:"index"`
	PriceConfigured      bool             `json:"priceConfigured" gorm:"index"`
	PriceCurrency        string           `json:"priceCurrency" gorm:"size:16;not null;default:credits"`
	BillingMode          string           `json:"billingMode" gorm:"size:32"`
	PriceVersion         int64            `json:"priceVersion"`
	CapabilityVersion    int64            `json:"capabilityVersion"`
	CapabilityConfigJSON string           `json:"-" gorm:"type:text"`
	CapabilityConfig     json.RawMessage  `json:"capabilityConfig,omitempty" gorm:"-"`
	CatalogModelKey      string           `json:"catalogModelKey" gorm:"size:120;not null;default:''"`
	ReferenceVideoBilling bool            `json:"referenceVideoBilling" gorm:"not null;default:false"`
	CreatedAt            time.Time        `json:"createdAt"`
	UpdatedAt            time.Time        `json:"updatedAt"`
	DeletedAt            gorm.DeletedAt   `json:"-" gorm:"index"`
	PriceTiers           []ChannelModelPriceTier `json:"priceTiers,omitempty" gorm:"-"`
}

// ChannelModelPriceTier 渠道模型价格档（影策同构）。
type ChannelModelPriceTier struct {
	ID                               string            `json:"id" gorm:"primaryKey;size:64"`
	ChannelModelID                   string            `json:"channelModelId" gorm:"index;size:64;not null"`
	Name                             string            `json:"name" gorm:"size:120"`
	SelectorJSON                     string            `json:"selectorJson,omitempty" gorm:"type:text"`
	ProviderModelKey                 string            `json:"providerModelKey,omitempty" gorm:"size:120"`
	BillingMode                      string            `json:"billingMode" gorm:"size:32"`
	UnitPriceMicrocredits            int64             `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits      int64             `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits     int64             `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits     int64             `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits int64             `json:"cacheWriteTokenPriceMicrocredits"`
	ReferenceVideoUnitPriceMicrocredits        int64    `json:"referenceVideoUnitPriceMicrocredits" gorm:"not null;default:0"`
	ReferenceVideoOutputTokenPriceMicrocredits int64    `json:"referenceVideoOutputTokenPriceMicrocredits" gorm:"not null;default:0"`
	TokenPriceRulesEnabled           bool              `json:"tokenPriceRulesEnabled"`
	TokenPriceRules                  []TokenPriceRule  `json:"tokenPriceRules" gorm:"serializer:json;type:text"`
	ImagePricing                     *ImagePricing     `json:"imagePricing,omitempty" gorm:"serializer:json;type:text"`
	CostPricing                      CreditCostPricing `json:"costPricing" gorm:"embedded;embeddedPrefix:cost_"`
	PriceConfigured                  bool              `json:"priceConfigured"`
	Enabled                          bool              `json:"enabled" gorm:"index"`
	SortOrder                        int               `json:"sortOrder"`
	CreatedAt                        time.Time         `json:"createdAt"`
	UpdatedAt                        time.Time         `json:"updatedAt"`
	DeletedAt                        gorm.DeletedAt    `json:"-" gorm:"index"`
}
