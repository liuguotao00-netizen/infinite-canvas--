package application

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// P0-1：取消只在 queued 且未发出请求时直接退款；运行中/请求在途一律待核对，绝不静默退款。
func TestCancelTaskUsesSubmissionRule(t *testing.T) {
	tests := []struct {
		name       string
		status     taskstate.TaskStatus
		dispatch   string
		wantReview bool
		wantOut    string
	}{
		{"queued pending 直接退款", taskstate.TaskStatusQueued, taskstate.DispatchPending, false, billingdto.SubmissionOutcomeNotSubmitted},
		{"queued sending 待核对", taskstate.TaskStatusQueued, taskstate.DispatchSending, true, billingdto.SubmissionOutcomeUnknown},
		{"running pending（同步请求在途）待核对", taskstate.TaskStatusRunning, taskstate.DispatchPending, true, billingdto.SubmissionOutcomeUnknown},
		{"running sending 待核对", taskstate.TaskStatusRunning, taskstate.DispatchSending, true, billingdto.SubmissionOutcomeUnknown},
	}
	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := testdb.OpenTestDB(t)
			var got []billingdto.TaskSettlementOutcome
			svc := New(store, Deps{
				Billing: BillingDeps{FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, outcome billingdto.TaskSettlementOutcome) error {
					got = append(got, outcome)
					return nil
				}},
			})
			task := generationdto.Task{
				ID: "task-cancel-rule-" + string(rune('a'+i)), UserID: "u-cancel", Type: "canvas_image", BillingOrderID: "order-cancel",
				Status: tc.status, ProviderDispatchState: tc.dispatch, RouteRun: 1, CreatedAt: time.Now(),
			}
			if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
				t.Fatal(err)
			}
			if err := svc.CancelTask(Actor{ID: "u-cancel"}, task.ID); err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 {
				t.Fatalf("finalize calls=%d", len(got))
			}
			if got[0].Review != tc.wantReview || got[0].Evidence.SubmissionOutcome != tc.wantOut {
				t.Fatalf("review=%v submission=%q, want %v/%q", got[0].Review, got[0].Evidence.SubmissionOutcome, tc.wantReview, tc.wantOut)
			}
			saved, _ := generationrepository.NewStore(store).GetTask(task.ID)
			if saved == nil || billingdto.DecodeSettlementEvidence(saved.SettlementEvidenceJSON).SubmissionOutcome != tc.wantOut {
				t.Fatalf("evidence not persisted: %+v", saved)
			}
		})
	}
}

// P0-6：草稿清理走状态 CAS，不得覆盖已 succeeded 的草稿；sending/accepted 草稿转待核对并持久化证据。
func TestFailStaleAgentDraftCASAndReview(t *testing.T) {
	store := testdb.OpenTestDB(t)
	var got []billingdto.TaskSettlementOutcome
	svc := New(store, Deps{
		Billing: BillingDeps{FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, outcome billingdto.TaskSettlementOutcome) error {
			got = append(got, outcome)
			return nil
		}},
	})
	now := time.Now()
	create := func(id string, status taskstate.TaskStatus, dispatch, requestID string) generationdto.Task {
		task := generationdto.Task{
			ID: id, UserID: "u-draft", Type: "canvas_text", ExecutionKind: generationdto.ExecutionKindAgentDraft,
			BillingOrderID: "order-" + id, Status: status, ProviderDispatchState: dispatch, ProviderRequestID: requestID, RouteRun: 1, CreatedAt: now,
		}
		if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
			t.Fatal(err)
		}
		return task
	}
	accepted := create("draft-accepted", taskstate.TaskStatusRunning, taskstate.DispatchAccepted, "up-1")
	queued := create("draft-queued", taskstate.TaskStatusQueued, taskstate.DispatchPending, "")
	done := create("draft-done", taskstate.TaskStatusSucceeded, taskstate.DispatchAccepted, "up-2")

	svc.failStaleAgentDraft(accepted, now)
	svc.failStaleAgentDraft(queued, now)
	// 已终态草稿：CAS 不命中，既不改状态也不触发计费。
	svc.failStaleAgentDraft(done, now)

	if len(got) != 2 {
		t.Fatalf("finalize calls=%d, want 2", len(got))
	}
	if !got[0].Review || got[0].Evidence.SubmissionOutcome != billingdto.SubmissionOutcomeAccepted {
		t.Fatalf("accepted draft outcome=%+v", got[0])
	}
	if got[1].Review || got[1].Evidence.SubmissionOutcome != billingdto.SubmissionOutcomeNotSubmitted {
		t.Fatalf("queued draft outcome=%+v", got[1])
	}
	repo := generationrepository.NewStore(store)
	if latest, _ := repo.GetTask(done.ID); latest == nil || latest.Status != taskstate.TaskStatusSucceeded {
		t.Fatalf("succeeded draft overwritten: %+v", latest)
	}
	latest, _ := repo.GetTask(accepted.ID)
	if latest == nil || latest.Status != taskstate.TaskStatusFailed || billingdto.DecodeSettlementEvidence(latest.SettlementEvidenceJSON).SubmissionOutcome != billingdto.SubmissionOutcomeAccepted {
		t.Fatalf("accepted draft not failed with evidence: %+v", latest)
	}
}
