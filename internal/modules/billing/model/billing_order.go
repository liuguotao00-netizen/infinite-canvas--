package model

// BillingOrder 系统渠道 AI 预授权账单持久化表模型（表 billing_orders）。
type BillingOrder struct {
	ID                               string `json:"id" gorm:"primaryKey;size:64"`
	UserID                           string `json:"userId" gorm:"size:64;not null;uniqueIndex:ux_billing_user_idempotency,priority:1"`
	RequestHash                      string `json:"-" gorm:"size:64"`
	BillingAccountID                 string `json:"billingAccountId" gorm:"size:80;index:idx_billing_orders_account_created,priority:1"`
	IdempotencyKey                   string `json:"idempotencyKey" gorm:"size:190;not null;uniqueIndex:ux_billing_user_idempotency,priority:2"`
	ModelKey                         string `json:"modelKey" gorm:"index;size:160;index:idx_billing_orders_settled_perf,priority:3,where:status = 'settled'"`
	ChannelID                        string `json:"channelId" gorm:"size:64;index;index:idx_billing_orders_settled_perf,priority:2,where:status = 'settled'"`
	TierID                           string `json:"tierId" gorm:"size:64"`
	PriceVersion                     int64  `json:"priceVersion"`
	GroupCode                        string `json:"groupCode" gorm:"size:40"`
	Capability                       string `json:"capability" gorm:"size:32"`
	Pool                             string `json:"pool" gorm:"size:16"`
	PricePolicy                      string `json:"pricePolicy,omitempty" gorm:"size:24;not null;default:''"`
	BillingMode                      string `json:"billingMode" gorm:"size:32"`
	PriceCurrency                    string `json:"priceCurrency" gorm:"size:16"`
	ReferenceVideoBilled             bool   `json:"referenceVideoBilled,omitempty" gorm:"not null;default:false"`
	BusinessQuantity                 int64  `json:"businessQuantity,omitempty" gorm:"not null;default:0"`
	ReferenceVideoSeconds            int64  `json:"referenceVideoSeconds,omitempty" gorm:"not null;default:0"`
	UnitPriceMicrocredits            int64  `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits      int64  `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits     int64  `json:"outputTokenPriceMicrocredits"`
	MultiplierBasisPoints            int64  `json:"multiplierBasisPoints"`
	Quantity                         int64  `json:"quantity"`
	ReservedAmountMicrocredits       int64  `json:"reservedAmountMicrocredits"`
	ActualAmountMicrocredits         int64  `json:"actualAmountMicrocredits"`
	RefundedAmountMicrocredits       int64  `json:"refundedAmountMicrocredits"`
	AmountMicrocredits               int64  `json:"amountMicrocredits"` // 报价预计金额（展示/消费上限来源，不等于实际冻结）
	Status                           string `json:"status" gorm:"size:24;index:idx_billing_orders_status_updated,priority:1"`
	FromPreferredMicro               int64  `json:"fromPreferredMicro"`
	FromGeneralMicro                 int64  `json:"fromGeneralMicro"`
	TeamID                           string `json:"teamId,omitempty" gorm:"size:64;index"`
	MembershipID                     string `json:"membershipId,omitempty" gorm:"size:64;index"`
	TaskID                           string `json:"taskId,omitempty" gorm:"size:64;index"`
	AgentTurnID                      string `json:"agentTurnId,omitempty" gorm:"size:64;index:idx_billing_orders_agent_turn"`
	ChargeLimitSet                   bool   `json:"chargeLimitSet" gorm:"not null;default:false"`
	ChargeLimitMicrocredits          int64  `json:"chargeLimitMicrocredits"`
	AuthorizedHoldLimitMicrocredits  int64  `json:"authorizedHoldLimitMicrocredits" gorm:"not null;default:0"`
	UncappedAmountMicrocredits       int64  `json:"uncappedAmountMicrocredits"`
	CachedTokenPriceMicrocredits     int64  `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits int64  `json:"cacheWriteTokenPriceMicrocredits"`
	TokenPriceRulesJSON              string `json:"-" gorm:"type:text"`
	TokenPriceRule                   int    `json:"tokenPriceRule"`
	InputTokens                      int64  `json:"inputTokens"`
	OutputTokens                     int64  `json:"outputTokens"`
	CachedTokens                     int64  `json:"cachedTokens"`
	CacheWriteTokens                 int64  `json:"cacheWriteTokens"`
	VideoFormulaTokens               int64  `json:"videoFormulaTokens"`
	ImageInputImages                 int64  `json:"imageInputImages"`
	ImageMaxOutputImages             int64  `json:"imageMaxOutputImages"`
	UsageSource                      string `json:"usageSource,omitempty" gorm:"size:32"`
	UsageAvailable                   bool   `json:"usageAvailable"`
	ErrorText                        string `json:"error,omitempty" gorm:"size:1000"`
	ProviderRequestID                string `json:"providerRequestId,omitempty" gorm:"size:190"`
	ImagePricingJSON                 string `json:"-" gorm:"type:text"`
	ImageUsageJSON                   string `json:"-" gorm:"type:text"`
	Note                             string `json:"note,omitempty" gorm:"size:500"`
	Scene                            string `json:"scene,omitempty" gorm:"size:80;index"`
	PriceSelectorJSON                string `json:"-" gorm:"type:text"`
	CurrencyRateMicrocredits         int64  `json:"currencyRateMicrocredits" gorm:"not null;default:0"`
	ResolvedBy                       string `json:"resolvedBy,omitempty" gorm:"size:64;index"`
	ResolutionNote                   string `json:"resolutionNote,omitempty" gorm:"size:500"`
	RefundedAt                       string `json:"refundedAt,omitempty" gorm:"size:64"`
	CreatedAt                        string `json:"createdAt" gorm:"size:64;index:idx_billing_orders_created_at;index:idx_billing_orders_account_created,priority:2"`
	UpdatedAt                        string `json:"updatedAt" gorm:"size:64;index:idx_billing_orders_status_updated,priority:2"`
	SettledAt                        string `json:"settledAt,omitempty" gorm:"size:64;index:idx_billing_orders_settled_perf,priority:1,where:status = 'settled'"`

	BillingCostSnapshot
}
