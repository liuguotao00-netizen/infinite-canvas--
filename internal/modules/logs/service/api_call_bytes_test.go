package service

import (
	"testing"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
	"mfncanvas/internal/platform/database"
)

func TestSumUserAPICallLogBytes(t *testing.T) {
	store := database.OpenTestDB(t)
	now := time.Now().UTC()
	if err := store.Create(&logsdto.ApiCallLog{
		ID: "log-bytes-1", UserID: "u-bytes", RequestKind: logsdto.ApiCallRequestKindCreate,
		Status: logsdto.ApiCallStatusSucceeded, RequestBody: "abcd", ResponseBody: "ef",
		CreatedAt: now, StartedAt: now, CreatedAtEpoch: now.Unix(), StorageBytes: 6,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&logsdto.ApiCallLog{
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
	if err := store.Migrator().DropTable(&logsdto.ApiCallLog{}); err != nil {
		t.Fatal(err)
	}
	if _, err := SumUserAPICallLogBytes(store, "u-bytes"); err == nil {
		t.Fatal("log byte query failure must propagate")
	}
}
