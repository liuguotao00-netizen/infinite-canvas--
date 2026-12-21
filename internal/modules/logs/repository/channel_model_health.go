package repository

import (
	database "mfncanvas/internal/platform/database"

	logsdto "mfncanvas/internal/modules/logs/dto"
)

const AdminModelHealthLogLimit = 50_000

// AdminModelHealthLogs 只读 request_kind=create 且 status 为 succeeded/failed 的日志。
func (store *Store) AdminModelHealthLogs(filter logsdto.AdminModelHealthLogFilter) ([]logsdto.ApiCallLog, error) {
	db := store.DB()
	var err error
	if len(filter.ChannelIDs) == 0 || !filter.To.After(filter.From) {
		return []logsdto.ApiCallLog{}, nil
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = AdminModelHealthLogLimit
	}
	var logs []logsdto.ApiCallLog
	query := db.Model(&logsdto.ApiCallLog{}).Select("channel_id", "model", "status", "status_code", "error_code", "error", "duration_ms", "created_at", "created_at_epoch").
		Where("channel_id IN ?", filter.ChannelIDs).
		Where("model <> ?", "").
		Where("request_kind = ?", logsdto.ApiCallRequestKindCreate).
		Where("status IN ?", []string{string(logsdto.ApiCallStatusSucceeded), string(logsdto.ApiCallStatusFailed)})
	query = database.CreatedRange(query, "api_call_logs.created_at", filter.From, filter.To)
	err = query.Order("created_at desc").Limit(limit).Find(&logs).Error
	return logs, err
}
