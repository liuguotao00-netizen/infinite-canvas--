package application

import (
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsrepository "mfncanvas/internal/modules/logs/repository"
)

// ChannelHealthAggregates 使用 PostgreSQL SQL 聚合 + 窗口函数返回各渠道模型 24h/7d 健康统计（无全局行数截断）。
func (svc Service) ChannelHealthAggregates(from, to time.Time, channelIDs []string) ([]logsrepository.AdminModelHealthAggregate, error) {
	return logsrepository.NewStore(svc.store).AdminModelHealthAggregates(logsdto.AdminModelHealthLogFilter{
		From: from, To: to, ChannelIDs: channelIDs,
	}, to)
}

// ChannelHealthDailyAggregates 使用 PostgreSQL 按 UTC 天 SQL 聚合返回 7 日可用率趋势桶。
func (svc Service) ChannelHealthDailyAggregates(from, to time.Time, channelIDs []string) ([]logsrepository.AdminModelHealthDailyAggregate, error) {
	return logsrepository.NewStore(svc.store).AdminModelHealthDailyAggregates(logsdto.AdminModelHealthLogFilter{
		From: from, To: to, ChannelIDs: channelIDs,
	})
}
