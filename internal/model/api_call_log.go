package model

import (
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	ApiCallStatusSucceeded ApiCallStatus = "succeeded"
	ApiCallStatusFailed    ApiCallStatus = "failed"

	ApiCallRequestKindCreate   = "create"
	ApiCallRequestKindPoll     = "poll"
	ApiCallRequestKindDownload = "download"
	ApiCallRequestKindUpload   = "upload"
	ApiCallRequestKindCancel   = "cancel"
)

type ApiCallStatus string

func APICallRequestKindLabel(kind string) string {
	switch strings.TrimSpace(kind) {
	case ApiCallRequestKindCreate:
		return "模型生成"
	case ApiCallRequestKindPoll:
		return "状态查询"
	case ApiCallRequestKindDownload:
		return "结果下载"
	case ApiCallRequestKindUpload:
		return "上传 OSS"
	case ApiCallRequestKindCancel:
		return "取消"
	case "":
		return "上游请求"
	default:
		return kind
	}
}

type ApiCallLog struct {
	APICallProtocol
	ID                     string                    `json:"id" gorm:"primaryKey;size:36"`
	UserID                 string                    `json:"userId" gorm:"index;size:36;index:idx_api_logs_user_created,priority:1"`
	TraceID                string                    `json:"traceId,omitempty" gorm:"index;size:96"`
	RequestID              string                    `json:"requestId,omitempty" gorm:"index;size:96"`
	UserDisplayName        string                    `json:"userDisplayName,omitempty" gorm:"-"`
	UserAccount            string                    `json:"userAccount,omitempty" gorm:"-"`
	ChannelID              string                    `json:"channelId" gorm:"index;size:36;index:idx_api_logs_channel_created,priority:1"`
	ChannelName            string                    `json:"channelName" gorm:"-"`
	TaskID                 string                    `json:"taskId,omitempty" gorm:"index;size:64"`
	TaskStatus             TaskStatus                `json:"taskStatus,omitempty" gorm:"-"`
	MediaStage             string                    `json:"mediaStage,omitempty" gorm:"-"`
	BillingOrderID         string                    `json:"billingOrderId,omitempty" gorm:"index;size:64"`
	BillingStatus          string                    `json:"billingStatus,omitempty" gorm:"-"`
	BillingReservedAmount  int64                     `json:"billingReservedMicrocredits" gorm:"-"`
	BillingSettledAmount   *int64                    `json:"billingSettledMicrocredits,omitempty" gorm:"-"`
	BillingAvailable       bool                      `json:"billingAvailable" gorm:"-"`
	CreditCostConfigured   bool                      `json:"creditCostConfigured" gorm:"-"`
	CreditCostMicrocredits *int64                    `json:"creditCostMicrocredits,omitempty" gorm:"-"`
	Source                 string                    `json:"source" gorm:"index;size:64"`
	Capability             string                    `json:"capability" gorm:"index;size:32"`
	Operation              string                    `json:"operation,omitempty" gorm:"size:64"`
	RequestKind            string                    `json:"requestKind" gorm:"index;size:24;index:idx_api_logs_kind_status_created,priority:1"`
	Billable               bool                      `json:"billable" gorm:"index"`
	APIFormat              string                    `json:"apiFormat,omitempty" gorm:"size:24"`
	Method                 string                    `json:"method" gorm:"size:16"`
	Path                   string                    `json:"path"`
	Model                  string                    `json:"model" gorm:"size:120;index:idx_api_logs_model_created,priority:1"`
	Status                 ApiCallStatus             `json:"status" gorm:"index;size:24;index:idx_api_logs_status_created,priority:1;index:idx_api_logs_kind_status_created,priority:2"`
	StatusCode             int                       `json:"statusCode"`
	DurationMs             int64                     `json:"durationMs"`
	PollCount              int                       `json:"pollCount"`
	ProviderStatus         string                    `json:"providerStatus,omitempty" gorm:"size:32"`
	InputTokens            int64                     `json:"inputTokens"`
	OutputTokens           int64                     `json:"outputTokens"`
	CachedTokens           int64                     `json:"cachedTokens"`
	CacheWriteTokens       int64                     `json:"cacheWriteTokens" gorm:"not null;default:0"`
	UsageAvailable         bool                      `json:"usageAvailable"`
	MediaCount             int                       `json:"mediaCount"`
	MediaPreviewURL        string                    `json:"mediaPreviewUrl,omitempty" gorm:"-"`
	MediaPreviewKind       string                    `json:"mediaPreviewKind,omitempty" gorm:"-"`
	MediaWidth             int                       `json:"mediaWidth,omitempty" gorm:"-"`
	MediaHeight            int                       `json:"mediaHeight,omitempty" gorm:"-"`
	VideoSeconds           int                       `json:"videoSeconds"`
	ProviderRequestID      string                    `json:"providerRequestId" gorm:"size:160;index"`
	RouteRun               int                       `json:"routeRun,omitempty" gorm:"index"`
	EstimatedCostMicros    int64                     `json:"estimatedCostMicros"`
	CostAvailable          bool                      `json:"costAvailable"`
	Currency               string                    `json:"currency" gorm:"size:16"`
	ErrorCode              string                    `json:"errorCode,omitempty" gorm:"index;size:80"`
	Error                  string                    `json:"error" gorm:"type:text"`
	ConcurrencyLimit       int                       `json:"concurrencyLimit"`
	UpstreamURL            string                    `json:"upstreamUrl" gorm:"type:text"`
	RequestContentType     string                    `json:"requestContentType,omitempty" gorm:"size:160"`
	RequestBody            string                    `json:"requestBody,omitempty" gorm:"type:text"`
	ResponseBody           string                    `json:"responseBody,omitempty" gorm:"type:text"`
	GenerationContentJSON  string                    `json:"-" gorm:"type:text"`
	GenerationContent      *APICallGenerationContent `json:"generationContent,omitempty" gorm:"-"`
	StartedAt              time.Time                 `json:"startedAt"`
	CreatedAt              time.Time                 `json:"createdAt" gorm:"index;index:idx_api_logs_user_created,priority:2;index:idx_api_logs_channel_created,priority:2;index:idx_api_logs_model_created,priority:2;index:idx_api_logs_status_created,priority:2;index:idx_api_logs_kind_status_created,priority:3"`
	CreatedAtEpoch         int64                     `json:"-" gorm:"index:idx_api_logs_created_epoch"`
	StorageBytes           int64                     `json:"-" gorm:"not null;default:0;index:idx_api_logs_user_storage,priority:2"`
}

func (a *ApiCallLog) BeforeCreate(tx *gorm.DB) error {
	if a.CreatedAtEpoch == 0 {
		if a.CreatedAt.IsZero() {
			a.CreatedAtEpoch = time.Now().Unix()
		} else {
			a.CreatedAtEpoch = a.CreatedAt.Unix()
		}
	}
	a.syncCountedStorageBytes()
	return nil
}

func (a *ApiCallLog) BeforeSave(tx *gorm.DB) error {
	a.syncCountedStorageBytes()
	return nil
}
