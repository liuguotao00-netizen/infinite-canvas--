package repository

import (
	"context"
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

func TestRecoveryAndMediaApprovalCardsBatchLoad(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := New(db)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	for i := 0; i < 4; i++ {
		intentID := fmt.Sprintf("intent-%d", i)
		card := &agentdto.ActionCard{
			Intent: agentdto.ActionIntent{
				ID:             intentID,
				ActionKey:      fmt.Sprintf("key-%d", i),
				UserID:         "u1",
				ProjectID:      "p1",
				ConversationID: "c1",
				Runtime:        "api",
				RunID:          "run-1",
				CallID:         fmt.Sprintf("call-%d", i),
				Tool:           "generate_image",
				Stage:          "media",
				Version:        1,
				Digest:         fmt.Sprintf("digest-%d", i),
				Command:        "{}",
				CreatedAt:      now.Add(time.Duration(i) * time.Second),
			},
			Approval: agentdto.Approval{
				ID:        fmt.Sprintf("appr-%d", i),
				IntentID:  intentID,
				State:     "approved",
				ExpiresAt: now.Add(time.Hour),
			},
			Attempt: agentdto.ExecutionAttempt{
				ID:        fmt.Sprintf("att-%d", i),
				IntentID:  intentID,
				State:     "ready",
				UpdatedAt: now.Add(-time.Minute),
			},
		}
		if err := store.StageAction(ctx, card); err != nil {
			t.Fatalf("StageAction %d failed: %v", i, err)
		}
	}

	mediaCards, err := store.MediaApprovalCardsForScope(ctx, "u1", "p1", []string{"approved"})
	if err != nil {
		t.Fatalf("MediaApprovalCardsForScope failed: %v", err)
	}
	if len(mediaCards) != 4 {
		t.Fatalf("expected 4 media approval cards, got %d", len(mediaCards))
	}
	for i, card := range mediaCards {
		wantIntent := fmt.Sprintf("intent-%d", i)
		if card.Intent.ID != wantIntent || card.Approval.IntentID != wantIntent || card.Attempt.IntentID != wantIntent {
			t.Fatalf("card %d mismatched: %+v", i, card)
		}
	}

	recovered, err := store.RecoveryCards(ctx, now)
	if err != nil {
		t.Fatalf("RecoveryCards failed: %v", err)
	}
	if len(recovered) != 4 {
		t.Fatalf("expected 4 recovery cards, got %d", len(recovered))
	}
	for _, card := range recovered {
		if card.Intent.ID == "" || card.Approval.IntentID != card.Intent.ID || card.Attempt.IntentID != card.Intent.ID {
			t.Fatalf("recovered card incomplete: %+v", card)
		}
	}
}

func TestGetWaitingCallsByIDsBatch(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := New(db)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	for i := 0; i < 3; i++ {
		w := &agentmodel.WaitingCall{
			ID:             fmt.Sprintf("wait-%d", i),
			UserID:         "u1",
			ProjectID:      "p1",
			ConversationID: "c1",
			Runtime:        "api",
			RunID:          "run-1",
			CallID:         fmt.Sprintf("call-%d", i),
			ToolName:       "generate_image",
			FormID:         fmt.Sprintf("form-%d", i),
			FormVersion:    1,
			Status:         agentdto.WaitingCallStatusReady,
			ExpiresAt:      now.Add(time.Hour),
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if err := store.CreateWaitingCall(ctx, w); err != nil {
			t.Fatalf("CreateWaitingCall %d failed: %v", i, err)
		}
	}

	got, err := store.GetWaitingCallsByIDs(ctx, []string{"wait-0", "wait-2", "wait-0", "missing", "  "})
	if err != nil {
		t.Fatalf("GetWaitingCallsByIDs failed: %v", err)
	}
	if len(got) != 2 || got["wait-0"] == nil || got["wait-2"] == nil || got["wait-0"].FormID != "form-0" || got["wait-2"].FormID != "form-2" {
		t.Fatalf("unexpected batch waiting calls: %+v", got)
	}
}
