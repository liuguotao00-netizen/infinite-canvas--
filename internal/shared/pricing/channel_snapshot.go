package pricing

// ChannelPriceTier 是渠道价档的纯定价快照，channels 与 billing 共用，避免跨模块互相导入。
type ChannelPriceTier struct {
	ID                                         string
	Name                                       string
	SelectorKey                                string
	Selector                                   map[string]string
	BillingMode                                string
	UnitPriceMicrocredits                      int64
	InputTokenPriceMicrocredits                int64
	OutputTokenPriceMicrocredits               int64
	CachedTokenPriceMicrocredits               int64
	CacheWriteTokenPriceMicrocredits           int64
	ReferenceVideoUnitPriceMicrocredits        int64
	ReferenceVideoOutputTokenPriceMicrocredits int64
	TokenPriceRulesEnabled                     bool
	TokenPriceRules                            []TokenPriceRule
	ImagePricing                               *ImagePricing
	CostPricing                                CreditCostPricing
	PriceConfigured                            bool
	Enabled                                    bool
	SortOrder                                  int
}

// ChannelPricing 是一次报价所需的渠道模型定价快照。
type ChannelPricing struct {
	ChannelID             string
	ModelKey              string
	Capability            string
	BillingMode           string
	PriceCurrency         string
	PriceVersion          int64
	ReferenceVideoBilling bool
	ImageMaxOutputs       int64
	Tiers                 []ChannelPriceTier
}
