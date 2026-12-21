package dto

import (
	taskstate "mfncanvas/internal/shared/taskstate"
	"strings"
	"time"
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
	ID                    string        `json:"id" gorm:"primaryKey;size:64"`
	UserID                string        `json:"userId" gorm:"index;size:64;index:idx_api_logs_user_created,priority:1"`
	TraceID               string        `json:"traceId" gorm:"not null;default:'';index;size:96"`
	RequestID             string        `json:"requestId" gorm:"not null;default:'';index;size:96"`
	ChannelID             string        `json:"channelId" gorm:"index;size:64;index:idx_api_logs_channel_created,priority:1"`
	TaskID                string        `json:"taskId,omitempty" gorm:"index;size:64"`
	BillingOrderID        string        `json:"billingOrderId,omitempty" gorm:"index;size:64"`
	Source                string        `json:"source" gorm:"index;size:64"`
	Capability            string        `json:"capability" gorm:"index;size:32"`
	Operation             string        `json:"operation,omitempty" gorm:"size:64"`
	RequestKind           string        `json:"requestKind" gorm:"index;size:24;index:idx_api_logs_kind_status_created,priority:1"`
	Billable              bool          `json:"billable" gorm:"index"`
	APIFormat             string        `json:"apiFormat,omitempty" gorm:"size:24"`
	Method                string        `json:"method" gorm:"size:16"`
	Path                  string        `json:"path"`
	Model                 string        `json:"model" gorm:"size:120;index:idx_api_logs_model_created,priority:1"`
	Status                ApiCallStatus `json:"status" gorm:"index;size:24;index:idx_api_logs_status_created,priority:1;index:idx_api_logs_kind_status_created,priority:2"`
	StatusCode            int           `json:"statusCode"`
	DurationMs            int64         `json:"durationMs"`
	PollCount             int           `json:"pollCount"`
	ProviderStatus        string        `json:"providerStatus,omitempty" gorm:"size:32"`
	InputTokens           int64         `json:"inputTokens"`
	OutputTokens          int64         `json:"outputTokens"`
	CachedTokens          int64         `json:"cachedTokens"`
	CacheWriteTokens      int64         `json:"cacheWriteTokens" gorm:"not null;default:0"`
	UsageAvailable        bool          `json:"usageAvailable"`
	MediaCount            int           `json:"mediaCount"`
	VideoSeconds          int           `json:"videoSeconds"`
	ProviderRequestID     string        `json:"providerRequestId" gorm:"size:160;index"`
	RouteRun              int           `json:"routeRun,omitempty" gorm:"index"`
	EstimatedCostMicros   int64         `json:"estimatedCostMicros"`
	CostAvailable         bool          `json:"costAvailable"`
	Currency              string        `json:"currency" gorm:"size:16"`
	ErrorCode             string        `json:"errorCode,omitempty" gorm:"index;size:80"`
	Error                 string        `json:"error" gorm:"type:text"`
	ConcurrencyLimit      int           `json:"concurrencyLimit"`
	UpstreamURL           string        `json:"upstreamUrl" gorm:"type:text"`
	RequestContentType    string        `json:"requestContentType,omitempty" gorm:"size:160"`
	RequestBody           string        `json:"requestBody,omitempty" gorm:"type:text"`
	ResponseBody          string        `json:"responseBody,omitempty" gorm:"type:text"`
	GenerationContentJSON string        `json:"-" gorm:"type:text"`
	StartedAt             time.Time     `json:"startedAt"`
	CreatedAt             time.Time     `json:"createdAt" gorm:"index;index:idx_api_logs_user_created,priority:2;index:idx_api_logs_channel_created,priority:2;index:idx_api_logs_model_created,priority:2;index:idx_api_logs_status_created,priority:2;index:idx_api_logs_kind_status_created,priority:3"`
	CreatedAtEpoch        int64         `json:"-" gorm:"index:idx_api_logs_created_epoch"`
	StorageBytes          int64         `json:"-" gorm:"not null;default:0;index:idx_api_logs_user_storage,priority:2"`
}

// APICallLogView 是查询/管理端响应 DTO：持久化实体 ApiCallLog + 运行时装饰字段。
// 所有展示字段只存在于查询 DTO，写库模型不再携带 gorm:"-" 字段，保证 entity 与 DTO 彻底分离。
type APICallLogView struct {
	ApiCallLog
	UserDisplayName        string                    `json:"userDisplayName,omitempty"`
	UserAccount            string                    `json:"userAccount,omitempty"`
	ChannelName            string                    `json:"channelName,omitempty"`
	TaskStatus             taskstate.TaskStatus      `json:"taskStatus,omitempty"`
	MediaStage             string                    `json:"mediaStage,omitempty"`
	BillingStatus          string                    `json:"billingStatus,omitempty"`
	BillingReservedAmount  int64                     `json:"billingReservedMicrocredits"`
	BillingSettledAmount   *int64                    `json:"billingSettledMicrocredits,omitempty"`
	BillingAvailable       bool                      `json:"billingAvailable"`
	CreditCostConfigured   bool                      `json:"creditCostConfigured"`
	CreditCostMicrocredits *int64                    `json:"creditCostMicrocredits,omitempty"`
	MediaPreviewURL        string                    `json:"mediaPreviewUrl,omitempty"`
	MediaPreviewKind       string                    `json:"mediaPreviewKind,omitempty"`
	MediaWidth             int                       `json:"mediaWidth,omitempty"`
	MediaHeight            int                       `json:"mediaHeight,omitempty"`
	GenerationContent      *APICallGenerationContent `json:"generationContent,omitempty"`
}

// View 把持久化实体转换为查询 DTO。
func (log ApiCallLog) View() APICallLogView { return APICallLogView{ApiCallLog: log} }

// APICallLogViews 批量转换实体为查询 DTO。
func APICallLogViews(logs []ApiCallLog) []APICallLogView {
	result := make([]APICallLogView, 0, len(logs))
	for _, item := range logs {
		result = append(result, item.View())
	}
	return result
}
