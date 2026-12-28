package bootstrap

import (
	"context"
	"log/slog"
	"testing"
	"time"

	logsapp "mfncanvas/internal/modules/logs/application"
	logsmodel "mfncanvas/internal/modules/logs/model"
	settingssvc "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/testutil/testdb"
)

// TestClientDiagnosticCleanupWorkerRunsIndependentlyOfAPILogCleanupDefault 验证：
// 即使默认配置 api_log_cleanup.Enabled == false（settingssvc.CleanupSchedule 返回空），
// 独立注册到 Lifecycle 的 client-diagnostic-cleanup 后台调度器仍无条件清理超过 7 天的客户端诊断报告并优雅退出。
func TestClientDiagnosticCleanupWorkerRunsIndependentlyOfAPILogCleanupDefault(t *testing.T) {
	db := testdb.OpenTestDB(t)

	// 确认默认环境下 api_log_cleanup 未开启，避免旧式“搭便车”模式静默跳过客户端诊断清理。
	spec, _, err := settingssvc.CleanupSchedule(db)
	if err != nil {
		t.Fatalf("CleanupSchedule: %v", err)
	}
	if spec != "" {
		t.Fatalf("expected default api_log_cleanup schedule disabled (empty spec), got %q", spec)
	}

	now := time.Now().UTC()
	rows := []logsmodel.ClientDiagnosticReport{
		{
			ID:          "diag_boot_expired",
			UserID:      "u-boot",
			Username:    "boot_user",
			Route:       "/canvas/boot-1",
			Fingerprint: "1111222233334444",
			Summary:     "超过7天诊断报告",
			PayloadJSON: `{"events":[]}`,
			CreatedAt:   now.AddDate(0, 0, -9),
		},
		{
			ID:          "diag_boot_recent",
			UserID:      "u-boot",
			Username:    "boot_user",
			Route:       "/canvas/boot-1",
			Fingerprint: "1111222233334444",
			Summary:     "近3天诊断报告",
			PayloadJSON: `{"events":[]}`,
			CreatedAt:   now.AddDate(0, 0, -3),
		},
	}
	for i := range rows {
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatalf("seed diagnostic %s: %v", rows[i].ID, err)
		}
	}

	logsApp := logsapp.New(db, logsapp.Deps{})
	lifecycle := NewLifecycle(context.Background(), slog.Default(), nil)
	lifecycle.GoWorker("client-diagnostic-cleanup", logsApp.RunClientDiagnosticCleanupWorker)

	deadline := time.Now().Add(3 * time.Second)
	for {
		var expiredCnt int64
		if err := db.Model(&logsmodel.ClientDiagnosticReport{}).Where("id = ?", "diag_boot_expired").Count(&expiredCnt).Error; err != nil {
			t.Fatalf("count expired: %v", err)
		}
		if expiredCnt == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("independent client-diagnostic-cleanup worker did not delete expired report when api_log_cleanup is disabled")
		}
		time.Sleep(15 * time.Millisecond)
	}

	var recentCnt int64
	if err := db.Model(&logsmodel.ClientDiagnosticReport{}).Where("id = ?", "diag_boot_recent").Count(&recentCnt).Error; err != nil || recentCnt != 1 {
		t.Fatalf("recent diagnostic report should be retained, count=%d err=%v", recentCnt, err)
	}

	if err := lifecycle.Shutdown(2 * time.Second); err != nil {
		t.Fatalf("lifecycle shutdown failed: %v", err)
	}
}
