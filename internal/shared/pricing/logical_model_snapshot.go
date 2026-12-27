package pricing

// LogicalModelPricing 是 billing 统一价报价所需的逻辑模型定价快照（纯数据，不依赖 channels/billing 模块类型）。
// 渠道价跟随模式下不使用该快照；统一价模式下用户售价只取此处的逻辑模型规则，供应商成本另按实际线路读取。
type LogicalModelPricing struct {
	ID                                         string
	Code                                       string
	RevisionID                                 string
	RevisionVersion                            int64
	PricePolicy                                string
	BillingMode                                string
	PriceCurrency                              string
	UnitPriceMicrocredits                      int64
	InputTokenPriceMicrocredits                int64
	OutputTokenPriceMicrocredits               int64
	CachedTokenPriceMicrocredits               int64
	CacheWriteTokenPriceMicrocredits           int64
	ReferenceVideoBilling                      bool
	ReferenceVideoUnitPriceMicrocredits        int64
	ReferenceVideoOutputTokenPriceMicrocredits int64
	ImagePricing                               *ImagePricing
}
