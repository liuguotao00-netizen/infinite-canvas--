package repository

import (
	"testing"
	"time"

	"mfncanvas/internal/model"
)

func TestQueryAPICallLogsHidesInternalKindsByDefault(t *testing.T) {
	openTaskLifecycleDB(t)
	db, err := DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Where("1 = 1").Delete(&model.ApiCallLog{}).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	rows := []model.ApiCallLog{
		{ID: "q-create", UserID: "u1", TaskID: "task-q", RequestKind: model.ApiCallRequestKindCreate, Capability: "image", Model: "demo", Status: model.ApiCallStatusSucceeded, Path: "/gen", Method: "POST", CreatedAt: now, StartedAt: now},
		{ID: "q-download", UserID: "u1", TaskID: "task-q", RequestKind: model.ApiCallRequestKindDownload, Capability: "image", Model: "demo", Status: model.ApiCallStatusSucceeded, Path: "/file.png", Method: "GET", CreatedAt: now, StartedAt: now},
	}
	for i := range rows {
		if err := SaveAPICallLog(rows[i]); err != nil {
			t.Fatal(err)
		}
	}
	filter := APICallLogFilter{AnalyticsFilter: AnalyticsFilter{From: now.Add(-time.Hour), To: now.Add(time.Hour)}}
	items, total, err := QueryAPICallLogs(filter)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(items) != 1 || items[0].ID != "q-create" {
		t.Fatalf("default recordType should hide download: total=%d items=%+v", total, items)
	}
	filter.RecordType = "download"
	items, total, err = QueryAPICallLogs(filter)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(items) != 1 || items[0].ID != "q-download" {
		t.Fatalf("download recordType: total=%d items=%+v", total, items)
	}
	filter.RecordType = "all"
	if _, total, err = QueryAPICallLogs(filter); err != nil || total != 2 {
		t.Fatalf("all recordType total=%d err=%v", total, err)
	}
	if res := db.Where("1 = 1").Delete(&model.ApiCallLog{}); res.Error != nil {
		t.Fatal(res.Error)
	}
}
