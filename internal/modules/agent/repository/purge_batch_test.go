package repository

import (
	"context"
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	agentmodel "mfncanvas/internal/modules/agent/model"
)

func TestDeleteByIDBatchesChunksAt5000(t *testing.T) {
	cases := []struct {
		total       int
		wantBatches []int
	}{
		{total: 0, wantBatches: nil},
		{total: 1, wantBatches: []int{1}},
		{total: 5000, wantBatches: []int{5000}},
		{total: 5001, wantBatches: []int{5000, 1}},
		{total: 12003, wantBatches: []int{5000, 5000, 2003}},
	}
	for _, tc := range cases {
		ids := make([]string, tc.total)
		for i := range ids {
			ids[i] = fmt.Sprintf("id-%d", i)
		}
		var sizes []int
		collected := make([]string, 0, tc.total)
		if err := deleteByIDBatches(ids, func(batch []string) error {
			if len(batch) > agentDeleteIDBatchSize {
				t.Fatalf("batch size %d exceeds %d", len(batch), agentDeleteIDBatchSize)
			}
			sizes = append(sizes, len(batch))
			collected = append(collected, batch...)
			return nil
		}); err != nil {
			t.Fatalf("total=%d unexpected err: %v", tc.total, err)
		}
		if len(sizes) != len(tc.wantBatches) {
			t.Fatalf("total=%d batches=%v, want %v", tc.total, sizes, tc.wantBatches)
		}
		for i := range sizes {
			if sizes[i] != tc.wantBatches[i] {
				t.Fatalf("total=%d batch[%d]=%d, want %d", tc.total, i, sizes[i], tc.wantBatches[i])
			}
		}
		if len(collected) != tc.total {
			t.Fatalf("total=%d collected=%d", tc.total, len(collected))
		}
	}
}

func TestPurgeProjectsAndUserDataDeletesArtifactsCleanly(t *testing.T) {
	db := testdb.OpenTestDB(t)
	now := time.Now().UTC()

	seedUserProject := func(userID, projectID, suffix string) {
		t.Helper()
		runID := "run-" + suffix
		intentID := "intent-" + suffix
		if err := db.Create(&agentmodel.AgentRun{
			ID: runID, UserID: userID, ProjectID: projectID, ConversationID: "conv-" + suffix,
			IdempotencyKey: "idem-" + suffix,
			Status:         "completed", CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatalf("seed run %s: %v", runID, err)
		}
		if err := db.Create(&agentmodel.AgentRunEvent{
			RunID: runID, Sequence: 1, Kind: "done", PayloadJSON: "{}", CreatedAt: now,
		}).Error; err != nil {
			t.Fatalf("seed event: %v", err)
		}
		if err := db.Create(&agentmodel.AgentRunContext{
			RunID: runID, MemoryMode: "auto", CreatedAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatalf("seed run context: %v", err)
		}
		if err := db.Create(&agentmodel.ActionIntent{
			ID: intentID, ActionKey: "ak-" + suffix, UserID: userID, ProjectID: projectID, ConversationID: "conv-" + suffix,
			Runtime: "pi", RunID: runID, CallID: "call-" + suffix, Tool: "t", Stage: "canvas",
			Version: 1, Revision: 1, PolicyRevision: 1, Command: "{}", Digest: "d", CreatedAt: now,
		}).Error; err != nil {
			t.Fatalf("seed intent: %v", err)
		}
		if err := db.Create(&agentmodel.Approval{
			ID: "appr-" + suffix, IntentID: intentID, State: "approved", ExpiresAt: now.Add(time.Hour),
		}).Error; err != nil {
			t.Fatalf("seed approval: %v", err)
		}
		if err := db.Create(&agentmodel.ExecutionAttempt{
			ID: "att-" + suffix, IntentID: intentID, State: "completed", UpdatedAt: now,
		}).Error; err != nil {
			t.Fatalf("seed attempt: %v", err)
		}
	}

	seedUserProject("u1", "p1", "u1p1")
	seedUserProject("u1", "p2", "u1p2")
	seedUserProject("u2", "p1", "u2p1")

	if err := db.Transaction(func(tx *gorm.DB) error {
		return DeleteProjectsDataTx(context.Background(), tx, "u1", []string{"p1"})
	}); err != nil {
		t.Fatalf("DeleteProjectsDataTx failed: %v", err)
	}

	var u1Runs, u2Runs, approvals int64
	db.Model(&agentmodel.AgentRun{}).Where("user_id = ?", "u1").Count(&u1Runs)
	db.Model(&agentmodel.AgentRun{}).Where("user_id = ?", "u2").Count(&u2Runs)
	db.Model(&agentmodel.Approval{}).Count(&approvals)
	if u1Runs != 1 || u2Runs != 1 || approvals != 2 {
		t.Fatalf("after DeleteProjectsDataTx: u1Runs=%d u2Runs=%d approvals=%d, want 1/1/2", u1Runs, u2Runs, approvals)
	}

	if err := db.Transaction(func(tx *gorm.DB) error {
		return DeleteUserDataTx(context.Background(), tx, "u1")
	}); err != nil {
		t.Fatalf("DeleteUserDataTx failed: %v", err)
	}
	db.Model(&agentmodel.AgentRun{}).Where("user_id = ?", "u1").Count(&u1Runs)
	db.Model(&agentmodel.AgentRun{}).Where("user_id = ?", "u2").Count(&u2Runs)
	db.Model(&agentmodel.Approval{}).Count(&approvals)
	if u1Runs != 0 || u2Runs != 1 || approvals != 1 {
		t.Fatalf("after DeleteUserDataTx: u1Runs=%d u2Runs=%d approvals=%d, want 0/1/1", u1Runs, u2Runs, approvals)
	}
}
