package dto

import "time"

type AnalyticsFilter struct {
	From       time.Time
	To         time.Time
	Location   *time.Location
	UserID     string
	Model      string
	ChannelID  string
	Capability string
}

func (f AnalyticsFilter) Loc() *time.Location {
	if f.Location != nil {
		return f.Location
	}
	return time.UTC
}

func (f AnalyticsFilter) DayKey(value time.Time) string {
	return value.In(f.Loc()).Format(time.DateOnly)
}

// AdminModelHealthLogFilter 是管理端模型健康日志查询过滤条件。
type AdminModelHealthLogFilter struct {
	From       time.Time
	To         time.Time
	ChannelIDs []string
	Limit      int
}
