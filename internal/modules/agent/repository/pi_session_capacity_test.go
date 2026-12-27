package repository

import (
	"context"
	"errors"
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

func TestPiSessionCapacityStopsAtBudget(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := New(db)
	ctx := context.Background()
	t.Logf("testing EnsurePiSessionCapacity on dialector=%s", db.Dialector.Name())

	base := time.Now().UTC().Add(-1 * time.Hour).Truncate(time.Second)
	// 精确 100 字节（包含多字节 UTF-8 中文字符，验证 SQLite/PG 均按字节长度统计）。
	payload100 := "中文" + strings.Repeat("a", 94)
	if len(payload100) != 100 {
		t.Fatalf("expected 100 bytes payload, got %d", len(payload100))
	}
	payload200 := strings.Repeat("b", 200)

	seedSession := func(userID, runID, sessionID, jsonl string, createdAt time.Time) {
		t.Helper()
		run := &agentdto.AgentRun{
			ID:             runID,
			UserID:         userID,
			ProjectID:      "p1",
			ConversationID: "c-" + runID,
			Status:         agentdto.RunStatusCompleted,
			IdempotencyKey: "idem-" + runID,
			RequestHash:    "hash-" + runID,
			Revision:       1,
			CreatedAt:      createdAt,
			UpdatedAt:      createdAt,
			StateJSON:      "{}",
		}
		if err := store.CreateRun(ctx, run); err != nil {
			t.Fatalf("create run %s: %v", runID, err)
		}
		if err := store.CreatePiSession(ctx, &agentmodel.AgentPiSession{
			ID:             sessionID,
			ConversationID: run.ConversationID,
			RunID:          runID,
			Revision:       1,
			SessionJSONL:   jsonl,
			CreatedAt:      createdAt,
			UpdatedAt:      createdAt,
		}); err != nil {
			t.Fatalf("create pi session %s: %v", sessionID, err)
		}
	}

	// u1 共 6 条历史快照（每条 100 字节，总计 600 字节），按创建时间递增。
	for i := 1; i <= 6; i++ {
		seedSession("u1", fmt.Sprintf("run-old-%d", i), fmt.Sprintf("ps-old-%d", i), payload100, base.Add(time.Duration(i)*time.Minute))
	}
	// keepRunID 与其他用户快照必须保持豁免。
	seedSession("u1", "run-keep", "ps-keep", payload100, base.Add(10*time.Minute))
	seedSession("u2", "run-other-user", "ps-other-user", payload200, base)

	assertPresent := func(wantPresent, wantDeleted []string) {
		t.Helper()
		for _, runID := range wantPresent {
			if _, found, err := store.LatestPiSessionByRun(ctx, runID); err != nil || !found {
				t.Fatalf("expected session for %s to remain, found=%v err=%v", runID, found, err)
			}
		}
		for _, runID := range wantDeleted {
			if _, found, err := store.LatestPiSessionByRun(ctx, runID); err != nil || found {
				t.Fatalf("expected session for %s to be evicted, found=%v err=%v", runID, found, err)
			}
		}
	}

	// maxBytes=500, incomingBytes=150：现有 600 字节需降至 <=350，应精确只淘汰最旧 3 条（剩余 300 字节）。
	if err := store.EnsurePiSessionCapacity(ctx, "u1", "run-keep", 500, 150); err != nil {
		t.Fatalf("EnsurePiSessionCapacity failed: %v", err)
	}
	assertPresent(
		[]string{"run-old-4", "run-old-5", "run-old-6", "run-keep", "run-other-user"},
		[]string{"run-old-1", "run-old-2", "run-old-3"},
	)

	// 恰好等于预算边界（300 + 100 == 400）：不得继续淘汰任何记录。
	if err := store.EnsurePiSessionCapacity(ctx, "u1", "run-keep", 400, 100); err != nil {
		t.Fatalf("EnsurePiSessionCapacity at exact boundary failed: %v", err)
	}
	assertPresent(
		[]string{"run-old-4", "run-old-5", "run-old-6", "run-keep", "run-other-user"},
		[]string{"run-old-1", "run-old-2", "run-old-3"},
	)

	// 仅需淘汰 1 条即达标（300 -> 200, 200 + 150 == 350）：只删 run-old-4。
	if err := store.EnsurePiSessionCapacity(ctx, "u1", "run-keep", 350, 150); err != nil {
		t.Fatalf("EnsurePiSessionCapacity single eviction failed: %v", err)
	}
	assertPresent(
		[]string{"run-old-5", "run-old-6", "run-keep", "run-other-user"},
		[]string{"run-old-1", "run-old-2", "run-old-3", "run-old-4"},
	)

	// 单快照超限或非法上限直接拒绝，不得删除任何现存记录。
	if err := store.EnsurePiSessionCapacity(ctx, "u1", "run-keep", 200, 201); !errors.Is(err, ErrPiSessionCapacityExceeded) {
		t.Fatalf("expected ErrPiSessionCapacityExceeded, got %v", err)
	}
	if err := store.EnsurePiSessionCapacity(ctx, "u1", "run-keep", 0, 10); !errors.Is(err, ErrPiSessionCapacityExceeded) {
		t.Fatalf("expected ErrPiSessionCapacityExceeded for maxBytes=0, got %v", err)
	}
	assertPresent(
		[]string{"run-old-5", "run-old-6", "run-keep", "run-other-user"},
		[]string{"run-old-1", "run-old-2", "run-old-3", "run-old-4"},
	)
}
