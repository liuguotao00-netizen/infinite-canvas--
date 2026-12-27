package repository

import (
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
)

// TestDeleteExpiredUploadReservationsDoesNotDropOverBatchRows 验证超过 1000 条过期/已消费预留时，
// 每次调用仅删除并返回本批查出的 <=1000 条 ID，绝不按宽泛条件把第 1001+ 条数据库记录一起删光导致分片目录泄漏。
func TestDeleteExpiredUploadReservationsDoesNotDropOverBatchRows(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC().Truncate(time.Second)
	expiredAt := now.Add(-time.Hour).Format(time.RFC3339)
	futureAt := now.Add(2 * time.Hour).Format(time.RFC3339)
	createdAt := now.Add(-2 * time.Hour).Format(time.RFC3339)
	day := now.Format("2006-01-02")

	const (
		totalCleanable = 1050
		totalActive    = 5
	)

	insertBatch := func(rows [][]any) {
		t.Helper()
		const chunk = 200
		for start := 0; start < len(rows); start += chunk {
			end := start + chunk
			if end > len(rows) {
				end = len(rows)
			}
			part := rows[start:end]
			placeholders := make([]string, len(part))
			args := make([]any, 0, len(part)*11)
			for i, r := range part {
				placeholders[i] = "(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"
				args = append(args, r...)
			}
			sql := "INSERT INTO upload_reservations (id, user_id, size, reserved_bytes, day, kind, status, expires_at, consumed_at, resource_id, created_at) VALUES " + strings.Join(placeholders, ",")
			if err := db.Exec(sql, args...).Error; err != nil {
				t.Fatalf("seed upload_reservations failed: %v", err)
			}
		}
	}

	expectedCleanable := make(map[string]struct{}, totalCleanable)
	seedRows := make([][]any, 0, totalCleanable+totalActive)
	for i := 0; i < totalCleanable; i++ {
		id := fmt.Sprintf("up-clean-%04d", i)
		expectedCleanable[id] = struct{}{}
		status := storagedto.UploadReservationStatusActive
		expires := expiredAt
		consumed := ""
		switch i % 3 {
		case 0:
			// 已过期
		case 1:
			// 状态已消费（即便未过期）
			status = storagedto.UploadReservationStatusConsumed
			expires = futureAt
		case 2:
			// consumed_at 非空（即便未过期）
			expires = futureAt
			consumed = expiredAt
		}
		seedRows = append(seedRows, []any{id, "u1", int64(1024), int64(1024), day, "image", status, expires, consumed, "", createdAt})
	}
	expectedActive := make(map[string]struct{}, totalActive)
	for i := 0; i < totalActive; i++ {
		id := fmt.Sprintf("up-active-%02d", i)
		expectedActive[id] = struct{}{}
		seedRows = append(seedRows, []any{id, "u1", int64(1024), int64(1024), day, "image", storagedto.UploadReservationStatusActive, futureAt, "", "", createdAt})
	}
	insertBatch(seedRows)

	// 第一批：严格删除并返回 1000 条，数据库中必须保留剩余 50 条待清理 + 5 条活跃记录。
	batch1, err := store.DeleteExpiredUploadReservations(now)
	if err != nil {
		t.Fatalf("first DeleteExpiredUploadReservations failed: %v", err)
	}
	if len(batch1) != uploadReservationDeleteBatchSize {
		t.Fatalf("first batch returned %d ids, want %d", len(batch1), uploadReservationDeleteBatchSize)
	}
	var remainingAfterFirst int64
	if err := db.Model(&storagemodel.UploadReservation{}).Count(&remainingAfterFirst).Error; err != nil {
		t.Fatalf("count remaining after first batch failed: %v", err)
	}
	wantRemaining := int64(totalCleanable - uploadReservationDeleteBatchSize + totalActive)
	if remainingAfterFirst != wantRemaining {
		t.Fatalf("remaining rows after first batch = %d, want %d (must not drop 1001+ rows silently)", remainingAfterFirst, wantRemaining)
	}

	// 第二批：清理并精准返回剩下的 50 条。
	batch2, err := store.DeleteExpiredUploadReservations(now)
	if err != nil {
		t.Fatalf("second DeleteExpiredUploadReservations failed: %v", err)
	}
	if len(batch2) != totalCleanable-uploadReservationDeleteBatchSize {
		t.Fatalf("second batch returned %d ids, want %d", len(batch2), totalCleanable-uploadReservationDeleteBatchSize)
	}

	// 第三批：无更多可清理记录。
	batch3, err := store.DeleteExpiredUploadReservations(now)
	if err != nil {
		t.Fatalf("third DeleteExpiredUploadReservations failed: %v", err)
	}
	if len(batch3) != 0 {
		t.Fatalf("third batch returned %d ids, want 0", len(batch3))
	}

	// 验证两批合集不重不漏覆盖全部 1050 条待清理 ID，且未误删活跃记录。
	seen := make(map[string]struct{}, totalCleanable)
	for _, id := range append(batch1, batch2...) {
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate deleted id returned: %s", id)
		}
		if _, ok := expectedCleanable[id]; !ok {
			t.Fatalf("unexpected id deleted: %s", id)
		}
		seen[id] = struct{}{}
	}
	if len(seen) != totalCleanable {
		t.Fatalf("total unique deleted ids = %d, want %d", len(seen), totalCleanable)
	}

	activeMap, err := store.ListActiveUploadReservationIDs(now)
	if err != nil {
		t.Fatalf("ListActiveUploadReservationIDs failed: %v", err)
	}
	if len(activeMap) != totalActive {
		t.Fatalf("remaining active reservations = %d, want %d", len(activeMap), totalActive)
	}
	for id := range expectedActive {
		if _, ok := activeMap[id]; !ok {
			t.Fatalf("active reservation %s was unexpectedly deleted", id)
		}
	}
}
