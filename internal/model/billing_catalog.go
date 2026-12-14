package model

import "encoding/json"

// 计价货币 / 计费模式（对齐 Yingce）。
const (
	PriceCurrencyCredits = "credits"
	PriceCurrencyUSD     = "USD"
	PriceCurrencyCNY     = "CNY"

	// PricePolicyChannel 跟随渠道售价（影策枚举）。
	PricePolicyChannel = "channel"
	PricePolicyUnified = "unified"
	// PricePolicyFollowChannel 历史别名；读写时归一为 PricePolicyChannel。
	PricePolicyFollowChannel = "follow_channel"

	BillingModeFixedRequest = "fixed_request"
	BillingModePerSecond    = "per_second"
	BillingModeToken        = "token"
	BillingModeImageUsage   = "image_usage"
)

// NormalizePricePolicy 将历史 follow_channel 归一为 channel。
func NormalizePricePolicy(value string) string {
	switch value {
	case "", PricePolicyFollowChannel:
		return PricePolicyChannel
	default:
		return value
	}
}

// LogicalModel 逻辑模型目录；默认 channel 跟渠道售价，unified 时用本表价格档覆盖。
// 选路真相：ActiveRevisionID → logical_model_routes → channel_models。
type LogicalModel struct {
	ID               string `json:"id" gorm:"primaryKey;size:64"`
	ModelKey         string `json:"modelKey" gorm:"uniqueIndex;size:160"`
	DisplayName      string `json:"displayName" gorm:"size:160"`
	Capability       string `json:"capability" gorm:"size:32;index"` // image|video|text|audio|workflow
	PriceCurrency    string `json:"priceCurrency" gorm:"size:16;not null;default:credits"`
	PricePolicy      string `json:"pricePolicy" gorm:"size:24;not null;default:channel"`
	BillingMode      string `json:"billingMode" gorm:"size:32;not null;default:fixed_request"`
	Enabled          bool   `json:"enabled" gorm:"index"`
	SortOrder        int    `json:"sortOrder"`
	Remark           string `json:"remark,omitempty" gorm:"size:500"`
	Icon             string `json:"icon,omitempty" gorm:"size:80"`
	// SourceChannelModelID 可选溯源；保存渠道模型不得自动覆盖前台合同。
	SourceChannelModelID string `json:"sourceChannelModelId,omitempty" gorm:"size:64;index"`
	LegacyModelIDsJSON   string `json:"-" gorm:"type:text"`
	RevisionSequence     int    `json:"-" gorm:"not null;default:0"`
	ActiveRevisionID     string `json:"activeRevisionId,omitempty" gorm:"size:64;index"`
	CreatedAt            string `json:"createdAt" gorm:"size:64"`
	UpdatedAt            string `json:"updatedAt" gorm:"size:64"`

	PriceTiers []ModelPriceTier `json:"priceTiers,omitempty" gorm:"foreignKey:ModelID;constraint:OnDelete:CASCADE"`
	// Routes 仅 API 装配；落库走 logical_model_routes。
	Routes []LogicalModelRoute `json:"routes,omitempty" gorm:"-"`
	// CapabilitySpec / DefaultOptions 读写走 revision；不落 logical_models 表。
	CapabilitySpec json.RawMessage `json:"capabilitySpec,omitempty" gorm:"-"`
	DefaultOptions json.RawMessage `json:"defaultOptions,omitempty" gorm:"-"`
}

// ModelPriceTier 价格档。
type ModelPriceTier struct {
	ID                               string           `json:"id" gorm:"primaryKey;size:64"`
	ModelID                          string           `json:"modelId" gorm:"index;size:64;not null"`
	Name                             string           `json:"name" gorm:"size:120"`
	SelectorJSON                     string           `json:"selectorJson,omitempty" gorm:"type:text"` // resolution 等
	BillingMode                      string           `json:"billingMode" gorm:"size:32;not null;default:fixed_request"`
	UnitPriceMicrocredits            int64            `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits      int64            `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits     int64            `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits     int64            `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits int64            `json:"cacheWriteTokenPriceMicrocredits"`
	ReferenceVideoUnitPriceMicrocredits        int64 `json:"referenceVideoUnitPriceMicrocredits" gorm:"not null;default:0"`
	ReferenceVideoOutputTokenPriceMicrocredits int64 `json:"referenceVideoOutputTokenPriceMicrocredits" gorm:"not null;default:0"`
	TokenPriceRulesEnabled           bool             `json:"tokenPriceRulesEnabled"`
	TokenPriceRules                  []TokenPriceRule `json:"tokenPriceRules" gorm:"serializer:json;type:text"`
	ImagePricing                     *ImagePricing    `json:"imagePricing,omitempty" gorm:"serializer:json;type:text"`
	CostPricing                      CreditCostPricing `json:"costPricing" gorm:"embedded;embeddedPrefix:cost_"`
	PriceConfigured                  bool             `json:"priceConfigured"`
	Enabled                          bool             `json:"enabled" gorm:"index"`
	SortOrder                        int              `json:"sortOrder"`
	CreatedAt                        string           `json:"createdAt" gorm:"size:64"`
	UpdatedAt                        string           `json:"updatedAt" gorm:"size:64"`
}

// CreditPolicy 全局算力倍率（存 settings key=credit_policy）。
type CreditPolicy struct {
	DefaultMultiplierBPS   int64            `json:"defaultMultiplierBasisPoints"`
	ModelMultiplierBPS     map[string]int64 `json:"modelMultiplierBasisPoints"`
	SignupBonusMicrocredits int64           `json:"signupBonusMicrocredits,omitempty"`
	CheckinBonusMicrocredits   int64 `json:"checkinBonusMicrocredits,omitempty"`
}

// BillingAutoRefundSetting 冻结积分自动退回（独立 settings 键，对齐影策）。
type BillingAutoRefundSetting struct {
	Enabled   bool   `json:"enabled"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}
