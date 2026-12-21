package repository

import (
	"fmt"
	"testing"
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/database"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestBillingReviewSnapshotsAreBounded(t *testing.T) {
	store := NewStore(database.OpenTestDB(t))
	now := time.Now().UTC()
	if err := store.CreateTask(&generationdto.Task{
		ID: "task-snap", UserID: "u1", Status: taskstate.TaskStatusSucceeded, BillingOrderID: "bo-1",
		ProviderRequestID: "up-1", SettlementEvidenceJSON: `{"delivered":true}`, ExecutionKind: generationdto.ExecutionKindStandard,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	got, err := GetBillingReviewSnapshot(store.DB(), "task-snap")
	if err != nil || got == nil || got.ProviderRequestID != "up-1" || got.BillingOrderID != "bo-1" {
		t.Fatalf("get snapshot=%+v err=%v", got, err)
	}
	missing, err := GetBillingReviewSnapshot(store.DB(), "no-such")
	if err != nil || missing != nil {
		t.Fatalf("missing snapshot=%+v err=%v", missing, err)
	}
	loaded, err := LoadBillingReviewSnapshots(store.DB(), []string{"task-snap", "task-snap", ""})
	if err != nil || len(loaded) != 1 {
		t.Fatalf("load=%v err=%v", loaded, err)
	}
	tooMany := make([]string, billingReviewSnapshotLimit+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("id-%d", i)
	}
	if _, err := LoadBillingReviewSnapshots(store.DB(), tooMany); err == nil {
		t.Fatal("oversized batch must fail")
	}
}
