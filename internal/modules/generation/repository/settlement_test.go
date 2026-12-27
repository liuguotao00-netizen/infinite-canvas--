package repository

import (
	"encoding/json"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestAutoRefundExclusionsSelectOnlyUndeliveredUncertainFreeFailedTasks(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now()
	createTask := func(task generationdto.Task) {
		if task.Status == "" {
			task.Status = taskstate.TaskStatusFailed
		}
		if task.CreatedAt.IsZero() {
			task.CreatedAt = now
		}
		if err := NewStore(store).CreateTask(&task); err != nil {
			t.Fatal(err)
		}
	}
	evidence := func(e billingdto.SettlementEvidence) string {
		raw, _ := json.Marshal(e)
		return string(raw)
	}
	createTask(generationdto.Task{ID: "task-refundable", UserID: "u1"})
	createTask(generationdto.Task{ID: "task-delivered", UserID: "u1", ResultJSON: `{"media":[{"url":"https://cdn.example/a.png"}]}`})
	createTask(generationdto.Task{ID: "task-recovery", UserID: "u1", MediaRecoveryJSON: "cipher"})
	createTask(generationdto.Task{ID: "task-persist-failed", UserID: "u1", ExecutionDiagnosticJSON: `{"code":"result_persistence_failed"}`})
	createTask(generationdto.Task{ID: "task-upstream-ok", UserID: "u1", SettlementEvidenceJSON: evidence(billingdto.SettlementEvidence{UpstreamSucceeded: true})})
	createTask(generationdto.Task{ID: "task-upstream-failed", UserID: "u1", SettlementEvidenceJSON: evidence(billingdto.SettlementEvidence{UpstreamFailed: true, SubmissionOutcome: billingdto.SubmissionOutcomeAccepted})})

	ids, err := NewStore(store).ListBillingReconcileCandidates(billingrepository.OpenReconcileBillingOrderIDs(store), nil, 100)
	if err != nil || len(ids) != 0 {
		t.Fatalf("no billing orders expected, got %d err=%v", len(ids), err)
	}
	// 无未结算账单时，FailedTaskIDs(store, true) 不扫历史已终态任务，返回空集。
	var emptyRefundable []string
	if err := store.Model(&generationmodel.Task{}).Where("id IN (?)", FailedTaskIDs(store, true)).Pluck("id", &emptyRefundable).Error; err != nil {
		t.Fatal(err)
	}
	if len(emptyRefundable) != 0 {
		t.Fatalf("without open billing orders expected empty refundable ids, got %v", emptyRefundable)
	}
	// LockRefundTask 同样排除已交付/恢复/结果失败/上游成功/上游已受理任务。
	for id, want := range map[string]bool{
		"task-refundable": true, "task-upstream-failed": false, "task-delivered": false,
		"task-recovery": false, "task-persist-failed": false, "task-upstream-ok": false,
	} {
		got, err := LockRefundTask(store, id, "u1")
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("LockRefundTask(%s)=%v want %v", id, got, want)
		}
	}
	// AutoRefundableBillingOrders 仅选 reserved/running 且超过宽限期、任务可退款的账单；排除 uncertain/settled。
	oldTime := time.Now().UTC().Add(-20 * time.Minute).Format(time.RFC3339)
	newTime := time.Now().UTC().Format(time.RFC3339)
	createOrder := func(id, taskID, status, updatedAt string) {
		if err := store.Table("billing_orders").Create(map[string]any{
			"id": id, "user_id": "u1", "idempotency_key": id, "request_hash": id, "task_id": taskID,
			"status": status, "reserved_amount_microcredits": 100, "updated_at": updatedAt, "created_at": updatedAt,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	createOrder("order-old-reserved", "task-refundable", billingdto.BillingStatusReserved, oldTime)
	createOrder("order-new-running", "task-refundable", billingdto.BillingStatusRunning, newTime)
	createOrder("order-uncertain", "task-refundable", billingdto.BillingStatusUncertain, oldTime)
	createOrder("order-settled", "task-refundable", billingdto.BillingStatusSettled, oldTime)
	createOrder("order-delivered-task", "task-delivered", billingdto.BillingStatusReserved, oldTime)
	createOrder("order-recovery-task", "task-recovery", billingdto.BillingStatusReserved, oldTime)
	createOrder("order-persist-failed-task", "task-persist-failed", billingdto.BillingStatusReserved, oldTime)
	createOrder("order-upstream-ok-task", "task-upstream-ok", billingdto.BillingStatusReserved, oldTime)
	createOrder("order-upstream-failed-task", "task-upstream-failed", billingdto.BillingStatusReserved, oldTime)

	// 关联未结算账单后，FailedTaskIDs(store, true) 在 Go 侧精确过滤，仅保留 task-refundable。
	var refundableIDs []string
	if err := store.Model(&generationmodel.Task{}).Where("id IN (?)", FailedTaskIDs(store, true)).Pluck("id", &refundableIDs).Error; err != nil {
		t.Fatal(err)
	}
	if len(refundableIDs) != 1 || refundableIDs[0] != "task-refundable" {
		t.Fatalf("refundable ids=%v want exactly [task-refundable]", refundableIDs)
	}
	candidates, err := billingrepository.NewStore(store).AutoRefundableBillingOrders(FailedTaskIDs(store, true), 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].ID != "order-old-reserved" {
		t.Fatalf("auto refund candidates=%+v", candidates)
	}
}
