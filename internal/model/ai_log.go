package model

const (
	AICallStatusSucceeded = "succeeded"
	AICallStatusFailed    = "failed"

	AICallRequestKindCreate   = "create"
	AICallRequestKindPoll     = "poll"
	AICallRequestKindDownload = "download"
)

type AICallLog struct {
	ID                  string  `json:"id" gorm:"primaryKey"`
	BillingOrderID      string  `json:"billingOrderId" gorm:"index;size:64"`
	UserID              string  `json:"userId" gorm:"index"`
	UserDisplayName     string  `json:"userDisplayName" gorm:"->;-:migration"`
	Endpoint            string  `json:"endpoint" gorm:"index"`
	Method              string  `json:"method" gorm:"size:16"`
	Model               string  `json:"model" gorm:"index"`
	ChannelID           string  `json:"channelId" gorm:"index"`
	ChannelName         string  `json:"channelName" gorm:"size:191"`
	RequestKind         string  `json:"requestKind" gorm:"size:24;index"`
	Status              string  `json:"status" gorm:"size:24;index"`
	StatusCode          int     `json:"statusCode"`
	Failed              bool    `json:"failed" gorm:"index"`
	DurationMs          int64   `json:"durationMs"`
	Credits             float64 `json:"credits" gorm:"type:decimal(20,2)"`
	InputTokens         int64   `json:"inputTokens"`
	OutputTokens        int64   `json:"outputTokens"`
	CachedTokens        int64   `json:"cachedTokens"`
	CacheWriteTokens    int64   `json:"cacheWriteTokens"`
	UsageAvailable      bool    `json:"usageAvailable"`
	EstimatedCostMicros int64   `json:"estimatedCostMicros"`
	CostAvailable       bool    `json:"costAvailable"`
	Currency            string  `json:"currency" gorm:"size:16"`
	Capability          string  `json:"capability" gorm:"size:32;index"`
	ProviderRequestID   string  `json:"providerRequestId" gorm:"size:191;index"`
	TaskID              string  `json:"taskId,omitempty" gorm:"size:64;index"`
	Billable            bool    `json:"billable" gorm:"index"`
	RequestBody         string  `json:"requestBody" gorm:"type:text"`
	ResponseBody        string  `json:"responseBody" gorm:"type:text"`
	Error               string  `json:"error" gorm:"type:text"`
	CreatedAt           string  `json:"createdAt" gorm:"index"`
}

type AICallLogList struct {
	Items []AICallLog `json:"items"`
	Total int         `json:"total"`
}
