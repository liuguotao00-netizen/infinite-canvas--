package model

// 计价货币 / 计费模式（对齐 Yingce）。
const (
	PriceCurrencyCredits = "credits"
	PriceCurrencyUSD     = "USD"
	PriceCurrencyCNY     = "CNY"

	BillingModeFixedRequest = "fixed_request"
	BillingModePerSecond    = "per_second"
	BillingModeToken        = "token"
	BillingModeImageUsage   = "image_usage"
)

// LogicalModel 逻辑模型（售价权威源；与渠道拆开）。
type LogicalModel struct {
	ID            string `json:"id" gorm:"primaryKey;size:64"`
	ModelKey      string `json:"modelKey" gorm:"uniqueIndex;size:160"`
	DisplayName   string `json:"displayName" gorm:"size:160"`
	Capability    string `json:"capability" gorm:"size:32;index"` // image|video|text|audio|workflow
	PriceCurrency string `json:"priceCurrency" gorm:"size:16;not null;default:credits"`
	BillingMode   string `json:"billingMode" gorm:"size:32;not null;default:fixed_request"`
	Enabled       bool   `json:"enabled" gorm:"index"`
	SortOrder     int    `json:"sortOrder"`
	Remark        string `json:"remark,omitempty" gorm:"size:500"`
	CreatedAt     string `json:"createdAt" gorm:"size:64"`
	UpdatedAt     string `json:"updatedAt" gorm:"size:64"`

	PriceTiers []ModelPriceTier `json:"priceTiers,omitempty" gorm:"foreignKey:ModelID;constraint:OnDelete:CASCADE"`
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
	ImagePricing                     *ImagePricing    `json:"imagePricing,omitempty" gorm:"serializer:json;type:text"`
	TimeRulesJSON                    string           `json:"timeRulesJson,omitempty" gorm:"type:text"`
	ContextRulesJSON                 string           `json:"contextRulesJson,omitempty" gorm:"type:text"`
	CostPricing                      CreditCostPricing `json:"costPricing" gorm:"embedded;embeddedPrefix:cost_"`
	PriceConfigured                  bool             `json:"priceConfigured"`
	Enabled                          bool             `json:"enabled" gorm:"index"`
	SortOrder                        int              `json:"sortOrder"`
	CreatedAt                        string           `json:"createdAt" gorm:"size:64"`
	UpdatedAt                        string           `json:"updatedAt" gorm:"size:64"`
}

// PriceTimeRule 分时规则：匹配时用 AlternateUnitMicrocredits（0 则乘 MultiplierBPS）。
type PriceTimeRule struct {
	DaysOfWeek               []int `json:"daysOfWeek"` // 0=Sunday … 6=Saturday；空=每天
	StartMinute              int   `json:"startMinute"` // 当日分钟 0–1440
	EndMinute                int   `json:"endMinute"`
	MultiplierBPS            int64 `json:"multiplierBps,omitempty"`
	AlternateUnitMicrocredits int64 `json:"alternateUnitMicrocredits,omitempty"`
}

// PriceContextRule 上下文规则：selector 键值全匹配时覆盖单价。
type PriceContextRule struct {
	Match                     map[string]string `json:"match"`
	UnitPriceMicrocredits     int64             `json:"unitPriceMicrocredits"`
	MultiplierBPS             int64             `json:"multiplierBps,omitempty"`
}

// CreditPolicy 全局算力倍率（存 settings key=credit_policy）。
type CreditPolicy struct {
	DefaultMultiplierBPS   int64            `json:"defaultMultiplierBasisPoints"`
	ModelMultiplierBPS     map[string]int64 `json:"modelMultiplierBasisPoints"`
	SignupBonusMicrocredits int64           `json:"signupBonusMicrocredits,omitempty"`
	CheckinBonusMicrocredits int64          `json:"checkinBonusMicrocredits,omitempty"`
}
