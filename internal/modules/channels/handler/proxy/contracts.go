package proxy

import (
	sql "database/sql"
	mediaconfig "mfncanvas/internal/shared/mediaconfig"
	taskstate "mfncanvas/internal/shared/taskstate"
	time "time"
)

type ModelChannel struct {
	ID                  string                               `json:"id"`
	APIFormat           string                               `json:"apiFormat,omitempty"`
	Name                string                               `json:"name"`
	BaseURL             string                               `json:"baseUrl"`
	APIKey              string                               `json:"apiKey"`
	Models              []string                             `json:"models"`
	InventoryModelCount int                                  `json:"inventoryModelCount,omitempty"`
	EnabledModelCount   int                                  `json:"enabledModelCount,omitempty"`
	Timeout             int                                  `json:"timeout"`
	Enabled             bool                                 `json:"enabled"`
	Remark              string                               `json:"remark"`
	UploadAPIKey        string                               `json:"uploadApiKey,omitempty"`
	BridgeID            string                               `json:"bridgeId,omitempty"`
	ModelCapabilities   map[string]string                    `json:"-"`
	RetiredModelsJSON   string                               `json:"-"`
	MediaTransport      *mediaconfig.ReferenceMediaTransport `json:"mediaTransport,omitempty"`
	RetiredModels       []string                             `json:"retiredModels,omitempty"`
	SortOrder           int                                  `json:"sortOrder"`
	CreatedAt           time.Time                            `json:"createdAt"`
	UpdatedAt           time.Time                            `json:"updatedAt"`
	DeletedAt           sql.NullTime                         `json:"-"`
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

type ApiCallStatus string

type APICallGenerationContent struct {
	Prompt     string                       `json:"prompt"`
	References []APICallGenerationReference `json:"references"`
	Source     string                       `json:"source"`
	Incomplete bool                         `json:"incomplete"`
	Note       string                       `json:"note,omitempty"`
}

type APICallGenerationReference struct {
	ID                string `json:"id"`
	Kind              string `json:"kind"`
	Label             string `json:"label"`
	Name              string `json:"name"`
	Role              string `json:"role,omitempty"`
	Available         bool   `json:"available"`
	UnavailableReason string `json:"unavailableReason,omitempty"`
	MediaURL          string `json:"mediaUrl,omitempty"`
}
