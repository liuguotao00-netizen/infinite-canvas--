package repository

import (
	"time"

	"mfncanvas/internal/model"
)

const AdminModelHealthLogLimit = 50_000

type AdminModelHealthLogFilter struct {
	From       time.Time
	To         time.Time
	ChannelIDs []string
	Limit      int
}

// AdminModelHealthLogs 只读 request_kind=create 且 status 为 succeeded/failed 的日志。
func AdminModelHealthLogs(filter AdminModelHealthLogFilter) ([]model.ApiCallLog, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	if len(filter.ChannelIDs) == 0 || !filter.To.After(filter.From) {
		return []model.ApiCallLog{}, nil
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = AdminModelHealthLogLimit
	}
	var logs []model.ApiCallLog
	query := db.Model(&model.ApiCallLog{}).Select("channel_id", "model", "status", "status_code", "error_code", "error", "duration_ms", "created_at", "created_at_epoch").
		Where("channel_id IN ?", filter.ChannelIDs).
		Where("model <> ?", "").
		Where("request_kind = ?", model.ApiCallRequestKindCreate).
		Where("status IN ?", []string{string(model.ApiCallStatusSucceeded), string(model.ApiCallStatusFailed)})
	query = whereTimeRange(query, "api_call_logs.created_at", filter.From, filter.To)
	err = query.Order("created_at desc").Limit(limit).Find(&logs).Error
	return logs, err
}
