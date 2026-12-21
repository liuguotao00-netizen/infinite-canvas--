package repository

import (
	logsdto "mfncanvas/internal/modules/logs/dto"
	"time"
)

// AnalyticsCreateAPICallLogsPage 仅读取 create 根日志并按 (created_at,id) keyset 稳定分页，
// 避免总览统计 poll/download 等附属记录与深 OFFSET 扫描。
func (store *Store) AnalyticsCreateAPICallLogsPage(filter logsdto.AnalyticsFilter, afterCreatedAt time.Time, afterID string, limit int) ([]logsdto.CallMetric, error) {
	if limit <= 0 {
		return nil, nil
	}
	query, err := store.BuildAPICallLogQuery(filter)
	if err != nil {
		return nil, err
	}
	query = query.Where("api_call_logs.request_kind = ?", logsdto.ApiCallRequestKindCreate)
	if afterID != "" {
		query = query.Where("(api_call_logs.created_at > ? OR (api_call_logs.created_at = ? AND api_call_logs.id > ?))", afterCreatedAt, afterCreatedAt, afterID)
	}
	var logs []logsdto.CallMetric
	err = query.
		Select("id", "task_id", "request_kind", "channel_id", "model", "capability", "status", "status_code", "error_code", "error", "duration_ms", "input_tokens", "output_tokens", "cached_tokens", "usage_available", "media_count", "video_seconds", "billing_order_id", "user_id", "created_at").
		Order("api_call_logs.created_at asc, api_call_logs.id asc").
		Limit(limit).
		Find(&logs).Error
	for i := range logs {
		logs[i].KindLabel = logsdto.APICallRequestKindLabel(logs[i].RequestKind)
	}
	return logs, err
}
