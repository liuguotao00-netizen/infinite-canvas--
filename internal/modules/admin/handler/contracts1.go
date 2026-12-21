package admin

import (
	taskstate "mfncanvas/internal/shared/taskstate"
	time "time"
)

// HTTP 边界保留原始字段与序列化约定，不携带持久化标签。
type CreditAccountPublic struct {
	AvailableMicrocredits      int64 `json:"availableMicrocredits"`
	ReservedMicrocredits       int64 `json:"reservedMicrocredits"`
	ImageAvailableMicrocredits int64 `json:"imageAvailableMicrocredits"`
	ImageReservedMicrocredits  int64 `json:"imageReservedMicrocredits"`
	VideoAvailableMicrocredits int64 `json:"videoAvailableMicrocredits"`
	VideoReservedMicrocredits  int64 `json:"videoReservedMicrocredits"`
}

type AdminUserLedgerList struct {
	Items []CreditLedgerEntry `json:"items"`
	Total int64               `json:"total"`
}

type CreditLedgerEntry struct {
	ID                         string           `json:"id"`
	AccountID                  string           `json:"accountId"`
	UserID                     string           `json:"userId"`
	TeamID                     string           `json:"teamId,omitempty"`
	MembershipID               string           `json:"membershipId,omitempty"`
	TransferID                 string           `json:"transferId,omitempty"`
	Type                       CreditLedgerType `json:"type"`
	AmountMicrocredits         int64            `json:"amountMicrocredits"`
	AvailableDeltaMicrocredits int64            `json:"availableDeltaMicrocredits"`
	ReservedDeltaMicrocredits  int64            `json:"reservedDeltaMicrocredits"`
	AvailableAfterMicrocredits int64            `json:"availableAfterMicrocredits"`
	ReservedAfterMicrocredits  int64            `json:"reservedAfterMicrocredits"`
	BillingOrderID             string           `json:"billingOrderId,omitempty"`
	PaymentOrderID             string           `json:"paymentOrderId,omitempty"`
	RedeemCodeID               string           `json:"redeemCodeId,omitempty"`
	ActorUserID                string           `json:"actorUserId,omitempty"`
	Model                      string           `json:"model,omitempty"`
	ChannelID                  string           `json:"channelId,omitempty"`
	Scene                      string           `json:"scene,omitempty"`
	Pool                       string           `json:"pool,omitempty"`
	ReferenceKey               *string          `json:"referenceKey,omitempty"`
	Note                       string           `json:"note,omitempty"`
	CreatedAt                  string           `json:"createdAt"`
	Amount                     float64          `json:"amount"`
	Balance                    float64          `json:"balance"`
	BalanceMicrocredits        int64            `json:"balanceMicrocredits"`
	UserDisplayName            string           `json:"userDisplayName,omitempty"`
	BillingStatus              string           `json:"billingStatus,omitempty"`
	ReservedMicrocredits       int64            `json:"reservedMicrocredits,omitempty"`
	ChargedMicrocredits        int64            `json:"chargedMicrocredits,omitempty"`
	RefundedMicrocredits       int64            `json:"refundedMicrocredits,omitempty"`
}

type CreditLedgerType string

type CreditPool string

type APICallLogQuery struct {
	AnalyticsQuery Query
	RecordType     string
	Keyword        string
	Status         string
	IDs            []string
	Page           int
	PageSize       int
}

type Query struct {
	From       string
	To         string
	TZ         string
	UserID     string
	Model      string
	ChannelID  string
	Capability string
}

type ApiCallLog struct {
	APICallProtocol
	ID                     string                    `json:"id"`
	UserID                 string                    `json:"userId"`
	TraceID                string                    `json:"traceId,omitempty"`
	RequestID              string                    `json:"requestId,omitempty"`
	UserDisplayName        string                    `json:"userDisplayName,omitempty"`
	UserAccount            string                    `json:"userAccount,omitempty"`
	ChannelID              string                    `json:"channelId"`
	ChannelName            string                    `json:"channelName"`
	TaskID                 string                    `json:"taskId,omitempty"`
	TaskStatus             taskstate.TaskStatus      `json:"taskStatus,omitempty"`
	MediaStage             string                    `json:"mediaStage,omitempty"`
	BillingOrderID         string                    `json:"billingOrderId,omitempty"`
	BillingStatus          string                    `json:"billingStatus,omitempty"`
	BillingReservedAmount  int64                     `json:"billingReservedMicrocredits"`
	BillingSettledAmount   *int64                    `json:"billingSettledMicrocredits,omitempty"`
	BillingAvailable       bool                      `json:"billingAvailable"`
	CreditCostConfigured   bool                      `json:"creditCostConfigured"`
	CreditCostMicrocredits *int64                    `json:"creditCostMicrocredits,omitempty"`
	Source                 string                    `json:"source"`
	Capability             string                    `json:"capability"`
	Operation              string                    `json:"operation,omitempty"`
	RequestKind            string                    `json:"requestKind"`
	Billable               bool                      `json:"billable"`
	APIFormat              string                    `json:"apiFormat,omitempty"`
	Method                 string                    `json:"method"`
	Path                   string                    `json:"path"`
	Model                  string                    `json:"model"`
	Status                 ApiCallStatus             `json:"status"`
	StatusCode             int                       `json:"statusCode"`
	DurationMs             int64                     `json:"durationMs"`
	PollCount              int                       `json:"pollCount"`
	ProviderStatus         string                    `json:"providerStatus,omitempty"`
	InputTokens            int64                     `json:"inputTokens"`
	OutputTokens           int64                     `json:"outputTokens"`
	CachedTokens           int64                     `json:"cachedTokens"`
	CacheWriteTokens       int64                     `json:"cacheWriteTokens"`
	UsageAvailable         bool                      `json:"usageAvailable"`
	MediaCount             int                       `json:"mediaCount"`
	MediaPreviewURL        string                    `json:"mediaPreviewUrl,omitempty"`
	MediaPreviewKind       string                    `json:"mediaPreviewKind,omitempty"`
	MediaWidth             int                       `json:"mediaWidth,omitempty"`
	MediaHeight            int                       `json:"mediaHeight,omitempty"`
	VideoSeconds           int                       `json:"videoSeconds"`
	ProviderRequestID      string                    `json:"providerRequestId"`
	RouteRun               int                       `json:"routeRun,omitempty"`
	EstimatedCostMicros    int64                     `json:"estimatedCostMicros"`
	CostAvailable          bool                      `json:"costAvailable"`
	Currency               string                    `json:"currency"`
	ErrorCode              string                    `json:"errorCode,omitempty"`
	Error                  string                    `json:"error"`
	ConcurrencyLimit       int                       `json:"concurrencyLimit"`
	UpstreamURL            string                    `json:"upstreamUrl"`
	RequestContentType     string                    `json:"requestContentType,omitempty"`
	RequestBody            string                    `json:"requestBody,omitempty"`
	ResponseBody           string                    `json:"responseBody,omitempty"`
	GenerationContentJSON  string                    `json:"-"`
	GenerationContent      *APICallGenerationContent `json:"generationContent,omitempty"`
	StartedAt              time.Time                 `json:"startedAt"`
	CreatedAt              time.Time                 `json:"createdAt"`
	CreatedAtEpoch         int64                     `json:"-"`
	StorageBytes           int64                     `json:"-"`
}

type APICallProtocol struct {
	ProtocolPluginID      string `json:"protocolPluginId,omitempty"`
	ProtocolPluginName    string `json:"protocolPluginName,omitempty"`
	ProtocolPluginVersion string `json:"protocolPluginVersion,omitempty"`
	ProtocolProviderID    string `json:"protocolProviderId,omitempty"`
}
