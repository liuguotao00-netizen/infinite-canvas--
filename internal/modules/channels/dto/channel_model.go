package dto

import (
	"encoding/json"
	pricevalue "mfncanvas/internal/shared/pricing"
	"time"
)

// ChannelModelTag 渠道模型标签（text + color）。
type ChannelModelTag struct {
	ID    string `json:"id,omitempty"`
	Text  string `json:"text"`
	Color string `json:"color"`
}

// ChannelModel 渠道内可执行模型 DTO。
type ChannelModel struct {
	ID                    string                  `json:"id"`
	ChannelID             string                  `json:"channelId"`
	ModelKey              string                  `json:"modelKey"`
	ProviderModelKey      string                  `json:"providerModelKey"`
	DisplayName           string                  `json:"displayName"`
	ChannelLabel          string                  `json:"channelLabel"`
	Tags                  []ChannelModelTag       `json:"tags"`
	Description           string                  `json:"description"`
	SortOrder             int                     `json:"sortOrder"`
	Icon                  string                  `json:"icon"`
	Capability            string                  `json:"capability"`
	Protocol              string                  `json:"protocol"`
	ProtocolRelease       string                  `json:"protocolRelease,omitempty"`
	Enabled               bool                    `json:"enabled"`
	PriceConfigured       bool                    `json:"priceConfigured"`
	PriceCurrency         string                  `json:"priceCurrency"`
	BillingMode           string                  `json:"billingMode"`
	PriceVersion          int64                   `json:"priceVersion"`
	CapabilityVersion     int64                   `json:"capabilityVersion"`
	CapabilityConfigJSON  string                  `json:"-"`
	CapabilityConfig      json.RawMessage         `json:"capabilityConfig,omitempty"`
	CatalogModelKey       string                  `json:"catalogModelKey"`
	ReferenceVideoBilling bool                    `json:"referenceVideoBilling"`
	CreatedAt             time.Time               `json:"createdAt"`
	UpdatedAt             time.Time               `json:"updatedAt"`
	PriceTiers            []ChannelModelPriceTier `json:"priceTiers,omitempty"`
}

// ChannelModelPriceTier 渠道模型价格档 DTO。
type ChannelModelPriceTier struct {
	ImagePricing   *pricevalue.ImagePricing     `json:"imagePricing,omitempty"`
	CostPricing    pricevalue.CreditCostPricing `json:"-"`
	ID             string                       `json:"id"`
	ChannelModelID string                       `json:"channelModelId"`
	SelectorKey    string                       `json:"selectorKey"`
	SelectorJSON   string                       `json:"-"`
	Selector       map[string]string            `json:"selector,omitempty"`
	Name           string                       `json:"name"`
	// Resolution / VideoSeconds 仅为数据库占位列。规格只存在 SelectorJSON；保存时固定为 "*" / 0。
	Resolution                                 string                      `json:"resolution"`
	VideoSeconds                               int                         `json:"videoSeconds"`
	ProviderModelKey                           string                      `json:"providerModelKey,omitempty"`
	BillingMode                                string                      `json:"billingMode"`
	UnitPriceMicrocredits                      int64                       `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits                int64                       `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits               int64                       `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits               int64                       `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits           int64                       `json:"cacheWriteTokenPriceMicrocredits"`
	ReferenceVideoUnitPriceMicrocredits        int64                       `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64                       `json:"referenceVideoOutputTokenPriceMicrocredits"`
	TokenPriceRulesEnabled                     bool                        `json:"tokenPriceRulesEnabled"`
	TokenPriceRules                            []pricevalue.TokenPriceRule `json:"tokenPriceRules"`
	PriceConfigured                            bool                        `json:"priceConfigured"`
	Enabled                                    bool                        `json:"enabled"`
	PriceVersion                               int64                       `json:"priceVersion"`
	SortOrder                                  int                         `json:"sortOrder"`
	CreatedAt                                  time.Time                   `json:"createdAt"`
	UpdatedAt                                  time.Time                   `json:"updatedAt"`
}
