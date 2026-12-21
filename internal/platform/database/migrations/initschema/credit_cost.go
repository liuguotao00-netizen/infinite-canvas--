package initschema

// CreditCostPricing 成本价（仅内部核算；勿随用户目录/报价公开）。
type CreditCostPricing struct {
	ImagePricing                               *ImagePricing `json:"imagePricing,omitempty" gorm:"serializer:json;type:text"`
	Configured                                 bool          `json:"configured" gorm:"not null;default:false"`
	UnitPriceMicrocredits                      int64         `json:"unitPriceMicrocredits" gorm:"not null;default:0"`
	InputTokenPriceMicrocredits                int64         `json:"inputTokenPriceMicrocredits" gorm:"not null;default:0"`
	OutputTokenPriceMicrocredits               int64         `json:"outputTokenPriceMicrocredits" gorm:"not null;default:0"`
	CachedTokenPriceMicrocredits               int64         `json:"cachedTokenPriceMicrocredits" gorm:"not null;default:0"`
	CacheWriteTokenPriceMicrocredits           int64         `json:"cacheWriteTokenPriceMicrocredits" gorm:"not null;default:0"`
	ReferenceVideoUnitPriceMicrocredits        int64         `json:"referenceVideoUnitPriceMicrocredits" gorm:"not null;default:0"`
	ReferenceVideoOutputTokenPriceMicrocredits int64         `json:"referenceVideoOutputTokenPriceMicrocredits" gorm:"not null;default:0"`
}

// BillingCostSnapshot settle 时固化的成本快照。
type BillingCostSnapshot struct {
	CostPricing     CreditCostPricing `json:"-" gorm:"embedded;embeddedPrefix:cost_"`
	CostBillingMode string            `json:"-" gorm:"size:32;not null;default:''"`
	CostQuantity    int64             `json:"-" gorm:"not null;default:0"`
}
