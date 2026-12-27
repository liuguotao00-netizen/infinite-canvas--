package service

import (
	logsrepository "mfncanvas/internal/modules/logs/repository"
	"mfncanvas/internal/testutil/testdb"

	"fmt"
	logsdto "mfncanvas/internal/modules/logs/dto"
	logsmodel "mfncanvas/internal/modules/logs/model"

	"testing"
	"time"
)

func TestQueryAPICallLogsHidesInternalKindsByDefault(t *testing.T) {
	store := testdb.OpenTestDB(t)

	db := store
	var err error
	if err := db.Where("1 = 1").Delete(&logsmodel.ApiCallLog{}).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	rows := []logsdto.ApiCallLog{
		{ID: "q-create", UserID: "u1", TaskID: "task-q", RequestKind: logsdto.ApiCallRequestKindCreate, Capability: "image", Model: "demo", Status: logsdto.ApiCallStatusSucceeded, Path: "/gen", Method: "POST", CreatedAt: now, StartedAt: now},
		{ID: "q-download", UserID: "u1", TaskID: "task-q", RequestKind: logsdto.ApiCallRequestKindDownload, Capability: "image", Model: "demo", Status: logsdto.ApiCallStatusSucceeded, Path: "/file.png", Method: "GET", CreatedAt: now, StartedAt: now},
	}
	for i := range rows {
		if err := logsrepository.NewStore(store).SaveAPICallLog(rows[i]); err != nil {
			t.Fatal(err)
		}
	}
	filter := logsrepository.APICallLogFilter{AnalyticsFilter: logsdto.AnalyticsFilter{From: now.Add(-time.Hour), To: now.Add(time.Hour)}}
	items, total, err := logsrepository.NewStore(store).QueryAPICallLogs(filter)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(items) != 1 || items[0].ID != "q-create" {
		t.Fatalf("default recordType should hide download: total=%d items=%+v", total, items)
	}
	filter.RecordType = "download"
	items, total, err = logsrepository.NewStore(store).QueryAPICallLogs(filter)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(items) != 1 || items[0].ID != "q-download" {
		t.Fatalf("download recordType: total=%d items=%+v", total, items)
	}
	filter.RecordType = "all"
	if _, total, err = logsrepository.NewStore(store).QueryAPICallLogs(filter); err != nil || total != 2 {
		t.Fatalf("all recordType total=%d err=%v", total, err)
	}
	if res := db.Where("1 = 1").Delete(&logsmodel.ApiCallLog{}); res.Error != nil {
		t.Fatal(res.Error)
	}
}

func TestFailedAPICallLogHistoryRemainsCompleteAtQuota(t *testing.T) {
	store := testdb.OpenTestDB(t)

	db := store
	const userID = "u-fail-history"
	if err := db.Where("user_id = ?", userID).Delete(&logsmodel.ApiCallLog{}).Error; err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	const failures = 205
	for i := 0; i < failures; i++ {
		created := base.Add(time.Duration(i) * time.Second)
		if err := logsrepository.NewStore(store).SaveAPICallLog(logsdto.ApiCallLog{
			ID: fmt.Sprintf("fail-history-%03d", i), UserID: userID, RequestKind: logsdto.ApiCallRequestKindCreate,
			Capability: "image", Model: "demo", Status: logsdto.ApiCallStatusFailed, Path: "/gen", Method: "POST",
			CreatedAt: created, StartedAt: created,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := logsrepository.NewStore(store).SaveAPICallLog(logsdto.ApiCallLog{
		ID: "success-history", UserID: userID, RequestKind: logsdto.ApiCallRequestKindCreate,
		Capability: "image", Model: "demo", Status: logsdto.ApiCallStatusSucceeded, Path: "/gen", Method: "POST",
		CreatedAt: base, StartedAt: base,
	}); err != nil {
		t.Fatal(err)
	}
	var failed, succeeded int64
	db.Model(&logsmodel.ApiCallLog{}).Where("user_id = ? AND status = ?", userID, logsdto.ApiCallStatusFailed).Count(&failed)
	db.Model(&logsmodel.ApiCallLog{}).Where("user_id = ? AND status = ?", userID, logsdto.ApiCallStatusSucceeded).Count(&succeeded)
	if failed != failures || succeeded != 1 {
		t.Fatalf("failed=%d succeeded=%d, want full failure history %d", failed, succeeded, failures)
	}
	var oldestKept logsmodel.ApiCallLog
	if err := db.Where("user_id = ? AND status = ?", userID, logsdto.ApiCallStatusFailed).Order("created_at asc").First(&oldestKept).Error; err != nil {
		t.Fatal(err)
	}
	if !oldestKept.CreatedAt.Equal(base) {
		t.Fatalf("oldest failure should be preserved, got %v", oldestKept.CreatedAt)
	}
	_ = db.Where("user_id = ?", userID).Delete(&logsmodel.ApiCallLog{}).Error
}
