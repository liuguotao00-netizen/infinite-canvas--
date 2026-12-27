package application

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsmodel "mfncanvas/internal/modules/logs/model"
	"mfncanvas/internal/platform/kernel"
)

func TestKeywordSearchExcludesBodiesUnlessExplicitAndWindowLimited(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	if err := store.Create(&logsmodel.ApiCallLog{
		ID: "log-body-1", UserID: "u", Model: "m", RequestBody: `{"prompt":"needle-in-body"}`,
		RequestKind: logsdto.ApiCallRequestKindCreate, Status: logsdto.ApiCallStatusSucceeded,
		CreatedAt: now, StartedAt: now, CreatedAtEpoch: now.Unix(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	window := time.Hour
	svc := New(store, Deps{
		UserDirectory:    func(db *gorm.DB) *gorm.DB { return db.Table("users").Select("id", "username", "display_name") },
		ChannelDirectory: func(db *gorm.DB) *gorm.DB { return db.Table("model_channels").Select("id", "name") },
		NormalizeAnalyticsFilter: func(AnalyticsQuery) logsdto.AnalyticsFilter {
			return logsdto.AnalyticsFilter{From: now.Add(-window), To: now.Add(time.Hour)}
		},
	})
	admin := Actor{ID: "admin", Role: "admin"}
	page, err := svc.AdminAPICallLogs(context.Background(), admin, APICallLogQuery{Keyword: "needle-in-body", Page: 1, PageSize: 20})
	if err != nil || page.Total != 0 {
		t.Fatalf("默认不得检索报文: total=%v err=%v", page, err)
	}
	page, err = svc.AdminAPICallLogs(context.Background(), admin, APICallLogQuery{Keyword: "needle-in-body", SearchBody: true, Page: 1, PageSize: 20})
	if err != nil || page.Total != 1 {
		t.Fatalf("显式 searchBody 应命中: %+v err=%v", page, err)
	}
	window = 30 * 24 * time.Hour
	_, err = svc.AdminAPICallLogs(context.Background(), admin, APICallLogQuery{Keyword: "needle-in-body", SearchBody: true, Page: 1, PageSize: 20})
	if appErr, ok := err.(*kernel.AppError); !ok || appErr.Status != kernel.CodeInvalidArgument {
		t.Fatalf("超过 7 天窗口应拒绝: %v", err)
	}
}
