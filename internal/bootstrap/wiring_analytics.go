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
		Tasks: func(filter logsdto.AnalyticsFilter, afterCreatedAt time.Time, afterID string, limit int) ([]generationdto.TaskMetric, error) {
			return generationsvc.AnalyticsTasksPage(db, filter, afterCreatedAt, afterID, limit)
		},
		Calls: func(filter logsdto.AnalyticsFilter, afterCreatedAt time.Time, afterID string, limit int) ([]logsdto.CallMetric, error) {
			return logssvc.AnalyticsCreateAPICallLogsPage(db, filter, afterCreatedAt, afterID, limit)
		},
		Export: func(filter logsdto.AnalyticsFilter, afterCreatedAt time.Time, afterID string, limit int) ([]logsdto.CallMetric, error) {
			return logssvc.AnalyticsAPICallLogsPage(db, filter, afterCreatedAt, afterID, limit)
		},
		Orders: func(f logsdto.AnalyticsFilter, afterCreatedAt, afterID string, limit int) ([]billingdto.OrderMetric, error) {
			return billingsvc.AnalyticsSettledBillingOrdersPage(db, billingdto.OrderFilter{
				UserID: f.UserID, Model: f.Model, ChannelID: f.ChannelID, Capability: f.Capability,
				From: f.From, To: f.To,
			}, afterCreatedAt, afterID, limit)
		},
		Balance: func() (int64, error) { return billingsvc.TotalCreditBalance(db) },
		Queued:  func() (int64, error) { return generationsvc.CurrentQueuedTaskCount(db) },
		Names:   func(ids []string) ([]usersdto.Name, error) { return userssvc.AnalyticsNames(db, ids) },
		Messages: func(ids []string, from, to time.Time, channelID string) (map[string]int64, error) {
			return generationsvc.ActivityCounts(db, ids, from, to, channelID)
		},
		Days: func(ids []string, from, to time.Time, loc *time.Location) (map[string]int64, error) {
			return canvassvc.ActivityCounts(db, ids, from, to, loc)
		},
		Assets: func(ids []string, from, to time.Time) (map[string]int64, error) {
			return userssvc.ActivityCounts(db, ids, from, to)
		},
		Resources: func(ids []string, from, to time.Time) (map[string]int64, error) {
			return storagesvc.ActivityCounts(db, ids, from, to)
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
