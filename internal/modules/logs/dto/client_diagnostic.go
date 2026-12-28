package dto

import "time"

// ClientDiagnosticEvent 描述客户端环形缓冲中的单条结构化诊断事件（已脱敏）。
type ClientDiagnosticEvent struct {
	ID         string `json:"id,omitempty"`
	Timestamp  string `json:"timestamp,omitempty"`
	Level      string `json:"level,omitempty"`
	Category   string `json:"category,omitempty"`
	Code       string `json:"code,omitempty"`
	Message    string `json:"message,omitempty"`
	Route      string `json:"route,omitempty"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
	RequestID  string `json:"requestId,omitempty"`
	ProjectID  string `json:"projectId,omitempty"`
	NodeID     string `json:"nodeId,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

// ClientDiagnosticPayload 是落库 payload_json 与管理端详情返回的完整脱敏诊断载荷。
type ClientDiagnosticPayload struct {
	Context map[string]any          `json:"context,omitempty"`
	Events  []ClientDiagnosticEvent `json:"events"`
}

// CreateClientDiagnosticReportRequest 是用户端上报客户端诊断报告的请求 DTO。
type CreateClientDiagnosticReportRequest struct {
	ProjectID string                  `json:"projectId,omitempty"`
	Route     string                  `json:"route,omitempty"`
	Summary   string                  `json:"summary,omitempty"`
	UserAgent string                  `json:"userAgent,omitempty"`
	Context   map[string]any          `json:"context,omitempty"`
	Events    []ClientDiagnosticEvent `json:"events"`
}

// CreateClientDiagnosticReportResult 是用户端上报成功后的最小回执 DTO。
type CreateClientDiagnosticReportResult struct {
	ID          string    `json:"id"`
	Fingerprint string    `json:"fingerprint"`
	CreatedAt   time.Time `json:"createdAt"`
}

// ClientDiagnosticReportFilter 是管理端查询客户端诊断列表的筛选与分页参数。
type ClientDiagnosticReportFilter struct {
	Keyword     string
	UserID      string
	ProjectID   string
	Fingerprint string
	From        time.Time
	To          time.Time
	Page        int
	PageSize    int
}

// ClientDiagnosticReportRecord 是 logs 仓储与服务层之间传递的客户端诊断持久化行投影（零 GORM 依赖）。
type ClientDiagnosticReportRecord struct {
	ID          string
	UserID      string
	Username    string
	ProjectID   string
	Route       string
	Fingerprint string
	Summary     string
	ErrorCount  int
	UserAgent   string
	PayloadJSON string
	CreatedAt   time.Time
}

// ClientDiagnosticReportSummary 是管理端客户端诊断列表项（不含大体积 payload，含近 7 天同指纹聚合计数）。
type ClientDiagnosticReportSummary struct {
	ID                   string    `json:"id"`
	UserID               string    `json:"userId"`
	Username             string    `json:"username"`
	ProjectID            string    `json:"projectId"`
	Route                string    `json:"route"`
	Fingerprint          string    `json:"fingerprint"`
	SameFingerprintCount int64     `json:"sameFingerprintCount"`
	Summary              string    `json:"summary"`
	ErrorCount           int       `json:"errorCount"`
	UserAgent            string    `json:"userAgent"`
	CreatedAt            time.Time `json:"createdAt"`
}

// ClientDiagnosticReportDetail 是管理端查看单条客户端诊断报告的完整详情（含完整脱敏 payload）。
type ClientDiagnosticReportDetail struct {
	ID                   string                  `json:"id"`
	UserID               string                  `json:"userId"`
	Username             string                  `json:"username"`
	ProjectID            string                  `json:"projectId"`
	Route                string                  `json:"route"`
	Fingerprint          string                  `json:"fingerprint"`
	SameFingerprintCount int64                   `json:"sameFingerprintCount"`
	Summary              string                  `json:"summary"`
	ErrorCount           int                     `json:"errorCount"`
	UserAgent            string                  `json:"userAgent"`
	Payload              ClientDiagnosticPayload `json:"payload"`
	CreatedAt            time.Time               `json:"createdAt"`
}

// ClientDiagnosticReportPage 是管理端客户端诊断列表分页响应 DTO。
type ClientDiagnosticReportPage struct {
	Items    []ClientDiagnosticReportSummary `json:"items"`
	Total    int64                           `json:"total"`
	Page     int                             `json:"page"`
	PageSize int                             `json:"pageSize"`
}

// DeleteClientDiagnosticReportsRequest 是管理端手动清理客户端诊断报告的可选请求体 DTO。
type DeleteClientDiagnosticReportsRequest struct {
	RetentionDays *int `json:"retentionDays,omitempty"`
}

// DeleteClientDiagnosticReportsResult 是管理端手动清理客户端诊断报告的返回结果 DTO。
type DeleteClientDiagnosticReportsResult struct {
	RetentionDays int   `json:"retentionDays"`
	Removed       int64 `json:"removed"`
}
