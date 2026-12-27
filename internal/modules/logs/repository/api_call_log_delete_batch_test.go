package repository

import (
	"context"
	"errors"
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	logsmodel "mfncanvas/internal/modules/logs/model"
)

func TestDeleteAPICallLogsBeforeInBatchesAndContextCancel(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC().Truncate(time.Second)
	cutoff := now.Add(-24 * time.Hour)
	oldTime := cutoff.Add(-time.Hour)
	newTime := cutoff.Add(time.Hour)

	const (
		totalOld = 1050
		totalNew = 5
	)

	rows := make([]logsmodel.ApiCallLog, 0, totalOld+totalNew)
	for i := 0; i < totalOld; i++ {
		epoch := oldTime.Unix()
		if i%10 == 0 {
			// 覆盖 created_at_epoch = 0 退回 created_at 比较的边界记录。
			epoch = 0
		}
		rows = append(rows, logsmodel.ApiCallLog{
			ID:             fmt.Sprintf("acl-old-%04d", i),
			UserID:         "u1",
			RequestKind:    "create",
			Status:         "succeeded",
			CreatedAt:      oldTime,
			CreatedAtEpoch: epoch,
		})
	}
	for i := 0; i < totalNew; i++ {
		rows = append(rows, logsmodel.ApiCallLog{
			ID:             fmt.Sprintf("acl-new-%02d", i),
			UserID:         "u1",
			RequestKind:    "create",
			Status:         "succeeded",
			CreatedAt:      newTime,
			CreatedAtEpoch: newTime.Unix(),
		})
	}
	if err := db.CreateInBatches(&rows, 200).Error; err != nil {
		t.Fatalf("seed api_call_logs failed: %v", err)
	}

	// 为部分旧日志（含第 1000+ 批）与新日志绑定 resource_references，验证随批删除联动清理。
	for _, logID := range []string{"acl-old-0000", "acl-old-1049", "acl-new-00"} {
		if err := db.Exec(
			`INSERT INTO resource_references (id, resource_id, owner_type, owner_id, user_id, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			"rref-"+logID, "res-"+logID, apiCallLogResourceRefOwnerType, logID, "u1", oldTime,
		).Error; err != nil {
			t.Fatalf("seed resource_references %s failed: %v", logID, err)
		}
	}

	// 已取消的 ctx 必须立即停止，不执行删除。
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	deleted, err := store.WithContext(canceledCtx).DeleteAPICallLogsBefore(cutoff)
	if !errors.Is(err, context.Canceled) || deleted != 0 {
		t.Fatalf("canceled DeleteAPICallLogsBefore = (%d, %v), want (0, context.Canceled)", deleted, err)
	}

	// 正常分批删除：应跨 2 批完整删除 1050 条旧日志及对应 resource_references，保留 5 条新日志。
	deleted, err = store.WithContext(context.Background()).DeleteAPICallLogsBefore(cutoff)
	if err != nil {
		t.Fatalf("DeleteAPICallLogsBefore failed: %v", err)
	}
	if deleted != totalOld {
		t.Fatalf("deleted = %d, want %d", deleted, totalOld)
	}
	var remainLogs int64
	if err := db.Model(&logsmodel.ApiCallLog{}).Count(&remainLogs).Error; err != nil {
		t.Fatalf("count remaining api_call_logs failed: %v", err)
	}
	if remainLogs != totalNew {
		t.Fatalf("remaining logs = %d, want %d", remainLogs, totalNew)
	}
	var remainRefs int64
	if err := db.Table("resource_references").Where("owner_type = ?", apiCallLogResourceRefOwnerType).Count(&remainRefs).Error; err != nil {
		t.Fatalf("count remaining resource_references failed: %v", err)
	}
	if remainRefs != 1 {
		t.Fatalf("remaining resource_references = %d, want 1 (only acl-new-00)", remainRefs)
	}
}
