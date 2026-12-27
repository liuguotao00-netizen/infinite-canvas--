package dto

const (
	BillingStatusReserved  = "reserved"
	BillingStatusRunning   = "running"
	BillingStatusSettled   = "settled"
	BillingStatusRefunded  = "refunded"
	BillingStatusUncertain = "uncertain"

	// SceneAgentDirectText 标识 Agent 同步流式模型步直连预占账单（不创建 tasks 行）。
	SceneAgentDirectText = "agent_direct_text"
)

// BillingOrder 系统渠道 AI 预授权账单 DTO。
type BillingOrder struct {
	ID                               string `json:"id"`
	UserID                           string `json:"userId"`
	RequestHash                      string `json:"-"`
	BillingAccountID                 string `json:"billingAccountId"`
	IdempotencyKey                   string `json:"idempotencyKey"`
	ModelKey                         string `json:"modelKey"`
	ChannelID                        string `json:"channelId"`
	TierID                           string `json:"tierId"`
	PriceVersion                     int64  `json:"priceVersion"`
	GroupCode                        string `json:"groupCode"`
	Capability                       string `json:"capability"`
	Pool                             string `json:"pool"`
	PricePolicy                      string `json:"pricePolicy,omitempty"`
	BillingMode                      string `json:"billingMode"`
	PriceCurrency                    string `json:"priceCurrency"`
	ReferenceVideoBilled             bool   `json:"referenceVideoBilled,omitempty"`
	BusinessQuantity                 int64  `json:"businessQuantity,omitempty"`
	ReferenceVideoSeconds            int64  `json:"referenceVideoSeconds,omitempty"`
	UnitPriceMicrocredits            int64  `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits      int64  `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits     int64  `json:"outputTokenPriceMicrocredits"`
	MultiplierBasisPoints            int64  `json:"multiplierBasisPoints"`
	Quantity                         int64  `json:"quantity"`
	ReservedAmountMicrocredits       int64  `json:"reservedAmountMicrocredits"`
	ActualAmountMicrocredits         int64  `json:"actualAmountMicrocredits"`
	RefundedAmountMicrocredits       int64  `json:"refundedAmountMicrocredits"`
	AmountMicrocredits               int64  `json:"amountMicrocredits"` // 报价预计金额（展示/消费上限来源，不等于实际冻结）
	Status                           string `json:"status"`
	FromPreferredMicro               int64  `json:"fromPreferredMicro"`
	FromGeneralMicro                 int64  `json:"fromGeneralMicro"`
	TeamID                           string `json:"teamId,omitempty"`
	MembershipID                     string `json:"membershipId,omitempty"`
	TaskID                           string `json:"taskId,omitempty"`
	AgentTurnID                      string `json:"agentTurnId,omitempty"`
	ChargeLimitSet                   bool   `json:"chargeLimitSet"`
	ChargeLimitMicrocredits          int64  `json:"chargeLimitMicrocredits"`
	AuthorizedHoldLimitMicrocredits  int64  `json:"authorizedHoldLimitMicrocredits"`
	UncappedAmountMicrocredits       int64  `json:"uncappedAmountMicrocredits"`
	CachedTokenPriceMicrocredits     int64  `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits int64  `json:"cacheWriteTokenPriceMicrocredits"`
	TokenPriceRulesJSON              string `json:"-"`
	TokenPriceRule                   int    `json:"tokenPriceRule"`
	InputTokens                      int64  `json:"inputTokens"`
	OutputTokens                     int64  `json:"outputTokens"`
	CachedTokens                     int64  `json:"cachedTokens"`
	CacheWriteTokens                 int64  `json:"cacheWriteTokens"`
	VideoFormulaTokens               int64  `json:"videoFormulaTokens"`
	ImageInputImages                 int64  `json:"imageInputImages"`
	ImageMaxOutputImages             int64  `json:"imageMaxOutputImages"`
	UsageSource                      string `json:"usageSource,omitempty"`
	UsageAvailable                   bool   `json:"usageAvailable"`
	ErrorText                        string `json:"error,omitempty"`
	ProviderRequestID                string `json:"providerRequestId,omitempty"`
	ImagePricingJSON                 string `json:"-"`
	ImageUsageJSON                   string `json:"-"`
	Note                             string `json:"note,omitempty"`
	Scene                            string `json:"scene,omitempty"`
	PriceSelectorJSON                string `json:"-"`
	CurrencyRateMicrocredits         int64  `json:"currencyRateMicrocredits"`
	ResolvedBy                       string `json:"resolvedBy,omitempty"`
	ResolutionNote                   string `json:"resolutionNote,omitempty"`
	RefundedAt                       string `json:"refundedAt,omitempty"`
	CreatedAt                        string `json:"createdAt"`
	UpdatedAt                        string `json:"updatedAt"`
	SettledAt                        string `json:"settledAt,omitempty"`

	BillingCostSnapshot
}
