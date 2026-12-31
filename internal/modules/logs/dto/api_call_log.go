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
	ID                    string        `json:"id"`
	UserID                string        `json:"userId"`
	TraceID               string        `json:"traceId"`
	RequestID             string        `json:"requestId"`
	ChannelID             string        `json:"channelId"`
	ChannelKeyID          string        `json:"channelKeyId,omitempty"`
	ChannelKeyMasked      string        `json:"channelKeyMasked,omitempty"`
	TaskID                string        `json:"taskId,omitempty"`
	BillingOrderID        string        `json:"billingOrderId,omitempty"`
	Source                string        `json:"source"`
	Capability            string        `json:"capability"`
	Operation             string        `json:"operation,omitempty"`
	RequestKind           string        `json:"requestKind"`
	Billable              bool          `json:"billable"`
	APIFormat             string        `json:"apiFormat,omitempty"`
	Method                string        `json:"method"`
	Path                  string        `json:"path"`
	Model                 string        `json:"model"`
	Status                ApiCallStatus `json:"status"`
	StatusCode            int           `json:"statusCode"`
	DurationMs            int64         `json:"durationMs"`
	FirstTokenMs          int64         `json:"firstTokenMs"`
	PollCount             int           `json:"pollCount"`
	ProviderStatus        string        `json:"providerStatus,omitempty"`
	InputTokens           int64         `json:"inputTokens"`
	OutputTokens          int64         `json:"outputTokens"`
	CachedTokens          int64         `json:"cachedTokens"`
	CacheWriteTokens      int64         `json:"cacheWriteTokens"`
	UsageAvailable        bool          `json:"usageAvailable"`
	MediaCount            int           `json:"mediaCount"`
	VideoSeconds          int           `json:"videoSeconds"`
	ProviderRequestID     string        `json:"providerRequestId"`
	RouteRun              int           `json:"routeRun,omitempty"`
	EstimatedCostMicros   int64         `json:"estimatedCostMicros"`
	CostAvailable         bool          `json:"costAvailable"`
	Currency              string        `json:"currency"`
	ErrorCode             string        `json:"errorCode,omitempty"`
	Error                 string        `json:"error"`
	ConcurrencyLimit      int           `json:"concurrencyLimit"`
	UpstreamURL           string        `json:"upstreamUrl"`
	RequestContentType    string        `json:"requestContentType,omitempty"`
	RequestBody           string        `json:"requestBody,omitempty"`
	ResponseBody          string        `json:"responseBody,omitempty"`
	GenerationContentJSON string        `json:"-"`
	StartedAt             time.Time     `json:"startedAt"`
	CreatedAt             time.Time     `json:"createdAt"`
	CreatedAtEpoch        int64         `json:"-"`
	StorageBytes          int64         `json:"-"`
}

// APICallLogView 是查询/管理端响应 DTO：ApiCallLog 契约字段 + 运行时装饰字段。
// 持久化表模型位于 logs/model，保证 ORM 实体与 HTTP DTO 彻底分离。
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
