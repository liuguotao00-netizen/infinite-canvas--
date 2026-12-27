package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestBillingReviewSnapshotNormalizesUpdatedAtToUTCRFC3339AcrossTimeZones(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ts := time.Date(2026, 4, 15, 16, 30, 45, 0, time.UTC)
	if err := db.Exec(
		`INSERT INTO tasks (id, user_id, idempotency_key, request_hash, execution_kind, status, billing_order_id, created_at, updated_at, storage_bytes) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0)`,
		"task-tz-1", "u1", "idem-tz-1", "hash-tz-1", "standard", "succeeded", "bo-tz-1", ts, ts,
	).Error; err != nil {
		t.Fatalf("seed task failed: %v", err)
	}

	readInZone := func(tz string) string {
		t.Helper()
		var got string
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SET LOCAL TIME ZONE '" + tz + "'").Error; err != nil {
				return err
			}
			snap, err := GetBillingReviewSnapshot(tx, "task-tz-1")
			if err != nil {
				return err
			}
			if snap == nil {
				t.Fatalf("snapshot missing under timezone %s", tz)
			}
			batch, err := LoadBillingReviewSnapshots(tx, []string{"task-tz-1"})
			if err != nil {
				return err
			}
			if batch["task-tz-1"].UpdatedAt != snap.UpdatedAt {
				t.Fatalf("batch UpdatedAt=%q != single UpdatedAt=%q", batch["task-tz-1"].UpdatedAt, snap.UpdatedAt)
			}
			got = snap.UpdatedAt.String()
			return nil
		})
		if err != nil {
			t.Fatalf("read snapshot under %s failed: %v", tz, err)
		}
		return got
	}

	utcStr := readInZone("UTC")
	shanghaiStr := readInZone("Asia/Shanghai")
	nyStr := readInZone("America/New_York")

	const want = "2026-04-15T16:30:45Z"
	if utcStr != want || shanghaiStr != want || nyStr != want {
		t.Fatalf("UpdatedAt mismatch across PG timezones: UTC=%q Shanghai=%q NY=%q, want %q", utcStr, shanghaiStr, nyStr, want)
	}
}
