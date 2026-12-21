package application

import (
	"context"
	"testing"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsrepository "mfncanvas/internal/modules/logs/repository"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsrepository "mfncanvas/internal/modules/settings/repository"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/observability"
)

func TestAPICallLogQuotaDropRecordsMetricAndKeepsFailures(t *testing.T) {
	store := database.OpenTestDB(t)
	if _, err := settingsrepository.SaveSettings(store, settingsdto.Settings[settingsdto.ChannelConfig]{
		Private: settingsdto.PrivateSetting[settingsdto.ChannelConfig]{
			Runtime: settingsdto.RuntimePolicySetting{Resource: settingsdto.RuntimeResourcePolicy{APICallLogCount: 1}},
		},
	}, time.Now().UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	metrics := observability.NewMetrics()
	svc := New(store, Deps{Metrics: metrics})
	now := time.Now()
	first := logsdto.ApiCallLog{
		ID: "metric-log-1", UserID: "u-metric", RequestKind: logsdto.ApiCallRequestKindCreate,
		Capability: "image", Model: "m", Status: logsdto.ApiCallStatusSucceeded, Path: "/gen", Method: "POST",
		CreatedAt: now, StartedAt: now,
	}
	if err := svc.LogAPICall(store, context.Background(), first); err != nil {
		t.Fatal(err)
	}
	second := first
	second.ID = "metric-log-2"
	second.CreatedAt = now.Add(time.Second)
	second.StartedAt = second.CreatedAt
	if err := svc.LogAPICall(store, context.Background(), second); err != nil {
		t.Fatal(err)
	}
	if got := metrics.SampleValue("api_log_drops_total", map[string]string{"reason": "quota"}); got != 1 {
		t.Fatalf("api log drops metric=%v want 1", got)
	}
	var count int64
	if err := store.Model(&logsdto.ApiCallLog{}).Where("user_id = ?", "u-metric").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("quota should drop second success log, count=%d", count)
	}
	// 失败日志即使在配额已满时也必须写入，不得被配额丢弃或滚动删除。
	failed := first
	failed.ID = "metric-log-failed"
	failed.Status = logsdto.ApiCallStatusFailed
	failed.Error = "upstream timeout"
	failed.CreatedAt = now.Add(2 * time.Second)
	failed.StartedAt = failed.CreatedAt
	if err := svc.LogAPICall(store, context.Background(), failed); err != nil {
		t.Fatal(err)
	}
	items, err := logsrepository.NewStore(store).ExportAPICallLogs(logsrepository.APICallLogFilter{
		AnalyticsFilter: logsdto.AnalyticsFilter{From: now.Add(-time.Hour), To: now.Add(time.Hour)},
	}, 100)
	if err != nil {
		t.Fatal(err)
	}
	foundFailure := false
	for _, item := range items {
		if item.ID == failed.ID {
			foundFailure = true
		}
	}
	if !foundFailure {
		t.Fatal("failed api log must be preserved at quota")
	}
}
