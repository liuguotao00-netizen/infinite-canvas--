package dto

import pricevalue "mfncanvas/internal/shared/pricing"

// 计价货币 / 计费模式。
const (
	PriceCurrencyCredits = "credits"
	PriceCurrencyUSD     = "USD"
	PriceCurrencyCNY     = "CNY"

	BillingModeFixedRequest = "fixed_request"
	BillingModePerSecond    = "per_second"
	BillingModeToken        = "token"
	BillingModeImageUsage   = "image_usage"
)

// ModelPriceTier 价档内存形状（渠道价档换算与 Quote 共用，不再挂逻辑模型表）。
type ModelPriceTier struct {
	ID                                         string                       `json:"id"`
	ModelID                                    string                       `json:"modelId,omitempty"`
	Name                                       string                       `json:"name"`
	SelectorKey                                string                       `json:"selectorKey,omitempty"`
	Selector                                   map[string]string            `json:"selector,omitempty"`
	BillingMode                                string                       `json:"billingMode"`
	UnitPriceMicrocredits                      int64                        `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits                int64                        `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits               int64                        `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits               int64                        `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits           int64                        `json:"cacheWriteTokenPriceMicrocredits"`
	ReferenceVideoUnitPriceMicrocredits        int64                        `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64                        `json:"referenceVideoOutputTokenPriceMicrocredits"`
	TokenPriceRulesEnabled                     bool                         `json:"tokenPriceRulesEnabled"`
	TokenPriceRules                            []pricevalue.TokenPriceRule  `json:"tokenPriceRules,omitempty"`
	ImagePricing                               *pricevalue.ImagePricing     `json:"imagePricing,omitempty"`
	CostPricing                                pricevalue.CreditCostPricing `json:"costPricing"`
	PriceConfigured                            bool                         `json:"priceConfigured"`
	Enabled                                    bool                         `json:"enabled"`
	SortOrder                                  int                          `json:"sortOrder"`
	CreatedAt                                  string                       `json:"createdAt,omitempty"`
	UpdatedAt                                  string                       `json:"updatedAt,omitempty"`
	ProviderModelKey                           string                       `json:"providerModelKey,omitempty"`
}

// CreditPolicy 全局算力倍率（存 settings key=credit_policy）。
type CreditPolicy struct {
	DefaultMultiplierBPS     int64            `json:"defaultMultiplierBasisPoints"`
	ModelMultiplierBPS       map[string]int64 `json:"modelMultiplierBasisPoints"`
	SignupBonusMicrocredits  int64            `json:"signupBonusMicrocredits,omitempty"`
	CheckinBonusMicrocredits int64            `json:"checkinBonusMicrocredits,omitempty"`
}

// BillingAutoRefundSetting 冻结积分自动退回。
type BillingAutoRefundSetting struct {
	Enabled   bool   `json:"enabled"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}
