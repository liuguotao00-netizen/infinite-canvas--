package service

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	"mfncanvas/internal/platform/observability"
)

func TestStorageOperationsAndBacklogMetricsCollected(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	metrics := observability.NewMetrics()
	users := &fakeStorageUsers{actor: Actor{ID: "u-metric-store", Role: "user"}}
	svc := NewService(store, ServiceDeps{
		Settings: &fakeSettingsGateway{},
		Users:    users,
		Metrics:  metrics,
		GoAsync:  func(fn func(context.Context)) { fn(context.Background()) },
	})
	if _, err := svc.UploadStorageObjectWithProvider(context.Background(), "metric.bin", "application/octet-stream", []byte("metric")); err != nil {
		t.Fatal(err)
	}
	if got := metrics.SampleValue("storage_operations_total", map[string]string{"provider": "local", "operation": "put", "result": "ok"}); got < 1 {
		t.Fatalf("storage put metric=%v", got)
	}
	// 生成一条删除任务后刷新积压指标。
	job := storagemodel.ResourceDeletionJob{
		ID: "metric-del-job", UserID: "u-metric-store", ResourceID: "res-1", ObjectKey: "obj-1",
		Status: storagedto.ResourceDeletionStatusPending, NextAttemptAt: time.Now().UTC(),
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := store.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	svc.RefreshStorageJobBacklog()
	if got := metrics.SampleValue("storage_job_backlog", map[string]string{"kind": "deletion", "status": "pending"}); got != 1 {
		t.Fatalf("storage deletion backlog metric=%v", got)
	}
}
