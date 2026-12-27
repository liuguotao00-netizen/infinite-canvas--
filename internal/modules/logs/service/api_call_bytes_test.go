package service

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsmodel "mfncanvas/internal/modules/logs/model"
)

func TestSumUserAPICallLogBytes(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	if err := store.Create(&logsmodel.ApiCallLog{
		ID: "log-bytes-1", UserID: "u-bytes", RequestKind: logsdto.ApiCallRequestKindCreate,
		Status: logsdto.ApiCallStatusSucceeded, RequestBody: "abcd", ResponseBody: "ef",
		CreatedAt: now, StartedAt: now, CreatedAtEpoch: now.Unix(), StorageBytes: 6,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&logsmodel.ApiCallLog{
		ID: "log-bytes-2", UserID: "other", RequestKind: logsdto.ApiCallRequestKindCreate,
		Status: logsdto.ApiCallStatusSucceeded, StorageBytes: 99,
		CreatedAt: now, StartedAt: now, CreatedAtEpoch: now.Unix(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	total, err := SumUserAPICallLogBytes(store, "u-bytes")
	if err != nil {
		t.Fatal(err)
	}
	if total != 6 {
		t.Fatalf("bytes=%d", total)
	}
	if err := store.Migrator().DropTable(&logsmodel.ApiCallLog{}); err != nil {
		t.Fatal(err)
	}
	if _, err := SumUserAPICallLogBytes(store, "u-bytes"); err == nil {
		t.Fatal("log byte query failure must propagate")
	}
}
