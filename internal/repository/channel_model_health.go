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
func AdminModelHealthLogs(filter AdminModelHealthLogFilter) ([]model.AICallLog, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	if len(filter.ChannelIDs) == 0 || !filter.To.After(filter.From) {
		return []model.AICallLog{}, nil
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = AdminModelHealthLogLimit
	}
	var logs []model.AICallLog
	err = db.Select("channel_id", "model", "status", "status_code", "error", "duration_ms", "created_at").
		Where("channel_id IN ?", filter.ChannelIDs).
		Where("model <> ?", "").
		Where("request_kind = ?", model.AICallRequestKindCreate).
		Where("status IN ?", []string{model.AICallStatusSucceeded, model.AICallStatusFailed}).
		Where("created_at >= ? AND created_at < ?", filter.From.UTC().Format(time.RFC3339Nano), filter.To.UTC().Format(time.RFC3339Nano)).
		Order("created_at desc").
		Limit(limit).
		Find(&logs).Error
	return logs, err
}
