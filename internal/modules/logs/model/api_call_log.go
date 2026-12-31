package model

import (
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
)

// ApiCallLog 上游模型调用与任务日志持久化表模型。
type ApiCallLog struct {
	logsdto.APICallProtocol
	ID                    string `gorm:"primaryKey;size:64"`
	UserID                string `gorm:"size:64;index:idx_api_logs_user_created,priority:1;index:idx_api_logs_user_storage,priority:1"`
	TraceID               string `gorm:"not null;default:'';index;size:96"`
	RequestID             string `gorm:"not null;default:'';index;size:96"`
	ChannelID             string `gorm:"size:64;index:idx_api_logs_channel_created,priority:1;index:idx_api_call_logs_health_7d,priority:3"`
	ChannelKeyID          string `gorm:"size:64;not null;default:''"`
	ChannelKeyMasked      string `gorm:"size:40;not null;default:''"`
	TaskID                string `gorm:"index;size:64"`
	BillingOrderID        string `gorm:"index;size:64"`
	Source                string `gorm:"index;size:64"`
	Capability            string `gorm:"index;size:32"`
	Operation             string `gorm:"size:64"`
	RequestKind           string `gorm:"size:24;index:idx_api_logs_kind_status_created,priority:1;index:idx_api_call_logs_health_7d,priority:1"`
	Billable              bool
	APIFormat             string `gorm:"size:24"`
	Method                string `gorm:"size:16"`
	Path                  string
	Model                 string                `gorm:"size:120;index:idx_api_logs_model_created,priority:1;index:idx_api_call_logs_health_7d,priority:4"`
	Status                logsdto.ApiCallStatus `gorm:"size:24;index:idx_api_logs_status_created,priority:1;index:idx_api_logs_kind_status_created,priority:2;index:idx_api_call_logs_health_7d,priority:2"`
	StatusCode            int
	DurationMs            int64
	FirstTokenMs          int64 `gorm:"not null;default:0"`
	PollCount             int
	ProviderStatus        string `gorm:"size:32"`
	InputTokens           int64
	OutputTokens          int64
	CachedTokens          int64
	CacheWriteTokens      int64 `gorm:"not null;default:0"`
	UsageAvailable        bool
	MediaCount            int
	VideoSeconds          int
	ProviderRequestID     string `gorm:"size:160;index"`
	RouteRun              int    `gorm:"index"`
	EstimatedCostMicros   int64
	CostAvailable         bool
	Currency              string `gorm:"size:16"`
	ErrorCode             string `gorm:"index;size:80"`
	Error                 string `gorm:"type:text"`
	ConcurrencyLimit      int
	UpstreamURL           string `gorm:"type:text"`
	RequestContentType    string `gorm:"size:160"`
	RequestBody           string `gorm:"type:text"`
	ResponseBody          string `gorm:"type:text"`
	GenerationContentJSON string `gorm:"type:text"`
	StartedAt             time.Time
	CreatedAt             time.Time `gorm:"index;index:idx_api_logs_user_created,priority:2;index:idx_api_logs_channel_created,priority:2;index:idx_api_logs_model_created,priority:2;index:idx_api_logs_status_created,priority:2;index:idx_api_logs_kind_status_created,priority:3;index:idx_api_call_logs_health_7d,priority:5"`
	CreatedAtEpoch        int64     `gorm:"index:idx_api_logs_created_epoch"`
	StorageBytes          int64     `gorm:"not null;default:0;index:idx_api_logs_user_storage,priority:2"`
}
