package repository

import (
	"context"
	"errors"
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	workflowsmodel "mfncanvas/internal/modules/workflows/model"
)

func TestCleanupComfyBridgeRequestsInBatchesAndContextCancel(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC().Truncate(time.Second)
	before := now.Add(-24 * time.Hour)
	inspectBefore := now.Add(-time.Hour)
	expiredReady := before.Add(-time.Minute)
	inspectExpiredReady := inspectBefore.Add(-time.Minute)
	freshReady := now.Add(-10 * time.Minute)

	const totalCleanable = 1050
	rows := make([]workflowsmodel.ComfyBridgeRequest, 0, totalCleanable+3)
	for i := 0; i < totalCleanable; i++ {
		kind := "run_workflow"
		readyAt := expiredReady
		status := "succeeded"
		if i%2 == 1 {
			status = "failed"
		}
		if i%5 == 0 {
			kind = "inspect_workflow"
			readyAt = inspectExpiredReady
		}
		ts := readyAt
		rows = append(rows, workflowsmodel.ComfyBridgeRequest{
			ID:             fmt.Sprintf("cbr-old-%04d", i),
			BridgeID:       "bridge-1",
			OwnerScope:     "user",
			OwnerID:        "u1",
			Kind:           kind,
			Status:         status,
			CleanupReadyAt: &ts,
			ExpiresAt:      now.Add(time.Hour),
			CreatedAt:      oldOrNow(readyAt),
			UpdatedAt:      oldOrNow(readyAt),
		})
	}
	// 3 条不应清理：未到期的普通任务、未到期的 inspect 任务、尚未完成（pending）任务。
	tsFresh := freshReady
	rows = append(rows,
		workflowsmodel.ComfyBridgeRequest{
			ID: "cbr-keep-run", BridgeID: "bridge-1", OwnerScope: "user", OwnerID: "u1",
			Kind: "run_workflow", Status: "succeeded", CleanupReadyAt: &tsFresh,
			ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
		},
		workflowsmodel.ComfyBridgeRequest{
			ID: "cbr-keep-inspect", BridgeID: "bridge-1", OwnerScope: "user", OwnerID: "u1",
			Kind: "inspect_workflow", Status: "succeeded", CleanupReadyAt: &tsFresh,
			ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
		},
		workflowsmodel.ComfyBridgeRequest{
			ID: "cbr-keep-pending", BridgeID: "bridge-1", OwnerScope: "user", OwnerID: "u1",
			Kind: "run_workflow", Status: "pending", CleanupReadyAt: nil,
			ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
		},
	)
	if err := db.CreateInBatches(&rows, 200).Error; err != nil {
		t.Fatalf("seed comfy_bridge_requests failed: %v", err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := store.WithContext(canceledCtx).CleanupComfyBridgeRequests(before, inspectBefore); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled CleanupComfyBridgeRequests err = %v, want context.Canceled", err)
	}

	if err := store.WithContext(context.Background()).CleanupComfyBridgeRequests(before, inspectBefore); err != nil {
		t.Fatalf("CleanupComfyBridgeRequests failed: %v", err)
	}
	var remaining []string
	if err := db.Model(&workflowsmodel.ComfyBridgeRequest{}).Order("id ASC").Pluck("id", &remaining).Error; err != nil {
		t.Fatalf("pluck remaining failed: %v", err)
	}
	if len(remaining) != 3 || remaining[0] != "cbr-keep-inspect" || remaining[1] != "cbr-keep-pending" || remaining[2] != "cbr-keep-run" {
		t.Fatalf("remaining = %v, want [cbr-keep-inspect cbr-keep-pending cbr-keep-run]", remaining)
	}
}

func oldOrNow(t time.Time) time.Time { return t }
