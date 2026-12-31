package bootstrap

import (
	"context"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/analytics"
	analyticshandler "mfncanvas/internal/modules/analytics/handler"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
)

// newAnalyticsService 在装配层注入各模块的只读指标查询，避免 analytics 模块反向依赖其它模块仓储。
func newAnalyticsService(db *gorm.DB) analytics.Service {
	return analytics.Service{
		Tasks: func(ctx context.Context, filter logsdto.AnalyticsFilter, afterCreatedAt time.Time, afterID string, limit int) ([]generationdto.TaskMetric, error) {
			return generationsvc.AnalyticsTasksPage(db.WithContext(ctx), filter, afterCreatedAt, afterID, limit)
		},
		Calls: func(ctx context.Context, filter logsdto.AnalyticsFilter, afterCreatedAt time.Time, afterID string, limit int) ([]logsdto.CallMetric, error) {
			return logssvc.AnalyticsCreateAPICallLogsPage(db.WithContext(ctx), filter, afterCreatedAt, afterID, limit)
		},
		Export: func(ctx context.Context, filter logsdto.AnalyticsFilter, afterCreatedAt time.Time, afterID string, limit int) ([]logsdto.CallMetric, error) {
			// 与仪表盘统计统一仅导出口径一致的 create 主请求，避免把轮询/取消日志混入运营报表。
			return logssvc.AnalyticsCreateAPICallLogsPage(db.WithContext(ctx), filter, afterCreatedAt, afterID, limit)
		},
		Orders: func(ctx context.Context, f logsdto.AnalyticsFilter, afterCreatedAt, afterID string, limit int) ([]billingdto.OrderMetric, error) {
			return billingsvc.AnalyticsSettledBillingOrdersPage(db.WithContext(ctx), billingdto.OrderFilter{
				UserID: f.UserID, Model: f.Model, ChannelID: f.ChannelID, Capability: f.Capability,
				From: f.From, To: f.To,
			}, afterCreatedAt, afterID, limit)
		},
		Balance: func(ctx context.Context) (int64, error) { return billingsvc.TotalCreditBalance(db.WithContext(ctx)) },
		Queued: func(ctx context.Context) (int64, error) {
			return generationsvc.CurrentQueuedTaskCount(db.WithContext(ctx))
		},
		Names: func(ctx context.Context, ids []string) ([]usersdto.Name, error) {
			return userssvc.AnalyticsNames(db.WithContext(ctx), ids)
		},
		Messages: func(ctx context.Context, ids []string, from, to time.Time, channelID string) (map[string]int64, error) {
			return generationsvc.ActivityCounts(db.WithContext(ctx), ids, from, to, channelID)
		},
		Days: func(ctx context.Context, ids []string, from, to time.Time, loc *time.Location) (map[string]int64, error) {
			return canvassvc.ActivityCounts(db.WithContext(ctx), ids, from, to, loc)
		},
		Assets: func(ctx context.Context, ids []string, from, to time.Time) (map[string]int64, error) {
			return userssvc.ActivityCounts(db.WithContext(ctx), ids, from, to)
		},
		Resources: func(ctx context.Context, ids []string, from, to time.Time) (map[string]int64, error) {
			return storagesvc.ActivityCounts(db.WithContext(ctx), ids, from, to)
		},
		ModelPerformance: func(ctx context.Context, filter logsdto.ModelPerformanceFilter) (*logsdto.ModelPerformanceRawAggregate, error) {
			return logssvc.ModelPerformanceAggregates(ctx, db, filter)
		},
		ModelPerformanceCredits: func(ctx context.Context, filter billingdto.ModelPerformanceCreditsFilter) (*billingdto.ModelPerformanceCreditsAggregate, error) {
			return billingsvc.QuerySettledCreditsForPerformance(ctx, db, filter)
		},
		ChannelNames: func(ctx context.Context, ids []string) (map[string]string, error) {
			_ = ids
			return channelssvc.HistoricalSystemChannelNames(db.WithContext(ctx))
		},
	}
}

func bindAnalyticsHTTP(svcStore *gorm.DB) analyticshandler.Endpoints {
	return analyticshandler.Endpoints{
		Analytics: newAnalyticsService(svcStore),
		UserFromContext: func(ctx context.Context) (analyticshandler.AuthUser, bool) {
			result0, result1 := userssvc.UserFromContext(ctx)
			return result0, result1
		},
	}
}
