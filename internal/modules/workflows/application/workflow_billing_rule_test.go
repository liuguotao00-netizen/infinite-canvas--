package application

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	"mfncanvas/internal/modules/workflows"
	taskstate "mfncanvas/internal/shared/taskstate"
)

type capturedOutcome struct {
	orderID string
	outcome WorkflowBillingOutcome
}

func newCapturingService(t *testing.T) (Service, *gorm.DB, *[]capturedOutcome) {
	t.Helper()
	store := testdb.OpenTestDB(t)
	captured := &[]capturedOutcome{}
	svc := New(store, Deps{
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome WorkflowBillingOutcome) error {
			*captured = append(*captured, capturedOutcome{orderID: orderID, outcome: outcome})
			return nil
		},
	})
	return svc, store, captured
}

func createWorkflowTask(t *testing.T, store *gorm.DB, id string, status taskstate.TaskStatus, dispatch, requestID string, created time.Time) {
	t.Helper()
	if err := generationrepository.NewStore(store).CreateTask(&generationdto.Task{
		ID: id, UserID: "u1", Type: "canvas_image", Provider: taskstate.WorkflowProviderRunningHub,
		Status: status, ProviderDispatchState: dispatch, ProviderRequestID: requestID,
		BillingOrderID: "order-" + id, Model: "wf-model", CreatedAt: created, UpdatedAt: created,
	}); err != nil {
		t.Fatal(err)
	}
}

// 失败终态的退款判定统一由 taskstate 规则决定：仅未提交或上游确认失败可退款，否则待核对。
func TestFinishWorkflowTaskFailureUsesSubmissionRule(t *testing.T) {
	tests := []struct {
		name       string
		status     taskstate.TaskStatus
		dispatch   string
		requestID  string
		kind       workflowFailure
		wantReview bool
		wantOutput string
		wantID     string
	}{
		{"pending 未提交退款", taskstate.TaskStatusQueued, taskstate.DispatchPending, "", failureDerived, false, "not_submitted", ""},
		{"sending 无确认待核对", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", failureDerived, true, "unknown", ""},
		{"accepted 无确认待核对", taskstate.TaskStatusRunning, taskstate.DispatchAccepted, "up-1", failureDerived, true, "accepted", "up-1"},
		{"sending 上游确认失败退款", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", failureConfirmed, false, "unknown", ""},
		{"已提交上游终态失败退款", taskstate.TaskStatusRunning, taskstate.DispatchAccepted, "up-2", failureConfirmed, false, "accepted", "up-2"},
		{"pending 强制待核对", taskstate.TaskStatusQueued, taskstate.DispatchPending, "", failureReview, true, "not_submitted", ""},
		{"落库失败带 upstreamID 待核对", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", workflowFailure{Review: true, UpstreamID: "up-3"}, true, "accepted", "up-3"},
	}
	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, store, captured := newCapturingService(t)
			id := "wf-rule-" + string(rune('a'+i))
			createWorkflowTask(t, store, id, tc.status, tc.dispatch, tc.requestID, time.Now().UTC())
			if err := svc.finishWorkflowTaskWithReview(context.Background(), store, id, "failed", nil, "失败", tc.kind); err != nil {
				t.Fatal(err)
			}
			if len(*captured) != 1 {
				t.Fatalf("outcomes=%d", len(*captured))
			}
			got := (*captured)[0].outcome
			if got.Review != tc.wantReview || got.Evidence.SubmissionOutcome != tc.wantOutput || got.ProviderRequestID != tc.wantID {
				t.Fatalf("review=%v submission=%q id=%q, want %v/%q/%q", got.Review, got.Evidence.SubmissionOutcome, got.ProviderRequestID, tc.wantReview, tc.wantOutput, tc.wantID)
			}
		})
	}
}

// P0-5：预建恢复锁行后检查 dispatch state，仅未发出请求才自动退款。
func TestRecoverStalePreparedWorkflowTasksReviewsSentRequests(t *testing.T) {
	svc, store, captured := newCapturingService(t)
	old := time.Now().Add(-10 * time.Minute).UTC()
	createWorkflowTask(t, store, "wf-prep-pending", taskstate.TaskStatusQueued, taskstate.DispatchPending, "", old)
	createWorkflowTask(t, store, "wf-prep-sending", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", old)
	createWorkflowTask(t, store, "wf-prep-unknown", taskstate.TaskStatusQueued, taskstate.DispatchUnknown, "", old)
	if _, err := svc.RecoverStalePreparedWorkflowTasks(context.Background(), time.Now().Add(-5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	reviewByOrder := map[string]bool{}
	for _, item := range *captured {
		reviewByOrder[item.orderID] = item.outcome.Review
	}
	if len(reviewByOrder) != 3 || reviewByOrder["order-wf-prep-pending"] || !reviewByOrder["order-wf-prep-sending"] || !reviewByOrder["order-wf-prep-unknown"] {
		t.Fatalf("review by order = %+v", reviewByOrder)
	}
}

// P0-7：Bridge 回传 succeeded 但产物无法解析，不得按普通失败静默退款。
func TestCompleteComfyBridgeUnparsableSuccessGoesToReview(t *testing.T) {
	_, db, bridge, _ := newComfyBridgeFixture(t)
	captured := &[]capturedOutcome{}
	svc := New(db, Deps{
		Poller: workflows.NewPoller(),
		FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome WorkflowBillingOutcome) error {
			*captured = append(*captured, capturedOutcome{orderID: orderID, outcome: outcome})
			return nil
		},
	})
	createWorkflowTask(t, db, "wf-comfy-bad", taskstate.TaskStatusQueued, taskstate.DispatchSending, "", time.Now().UTC())
	if err := db.Table("tasks").Where("id = ?", "wf-comfy-bad").Update("provider", taskstate.WorkflowProviderComfyUI).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.QueueComfyBridge(db, "personal", "owner-1", bridge.ID, "wf-comfy-bad", "image", map[string]any{"mode": "image"}); err != nil {
		t.Fatal(err)
	}
	job, err := svc.PollComfyBridge(context.Background(), comfyBridgeRef(bridge), "execute")
	if err != nil || job == nil {
		t.Fatalf("poll job=%v err=%v", job, err)
	}
	ok, err := svc.CompleteComfyBridge(context.Background(), comfyBridgeRef(bridge), job.ID, job.LeaseToken, "succeeded", map[string]any{"media": "not-an-array"}, "", "")
	if err != nil || !ok {
		t.Fatalf("complete ok=%v err=%v", ok, err)
	}
	if len(*captured) != 1 || !(*captured)[0].outcome.Review {
		t.Fatalf("outcomes = %+v, want one review outcome", *captured)
	}
}
