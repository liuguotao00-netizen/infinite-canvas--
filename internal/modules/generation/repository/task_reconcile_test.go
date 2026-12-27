package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	generationdto "mfncanvas/internal/modules/generation/dto"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestListBillingReconcileCandidatesUsesBillingProjection(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	if _, err := store.ListBillingReconcileCandidates(nil, nil, 20); err == nil {
		t.Fatal("missing billing projection must fail")
	}

	base := time.Now().UTC().Add(-time.Hour)
	createTask := func(id, orderID string, status taskstate.TaskStatus, created time.Time) {
		if err := store.CreateTask(&generationdto.Task{
			ID: id, UserID: "u1", Status: status, BillingOrderID: orderID, CreatedAt: created, UpdatedAt: created,
		}); err != nil {
			t.Fatal(err)
		}
	}
	createOrder := func(id, taskID, status string) {
		if err := db.Table("billing_orders").Create(map[string]any{
			"id": id, "user_id": "u1", "idempotency_key": id, "request_hash": id, "task_id": taskID, "status": status,
			"reserved_amount_microcredits": 100, "created_at": base.Format(time.RFC3339), "updated_at": base.Format(time.RFC3339),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	createTask("task-a", "order-a", taskstate.TaskStatusSucceeded, base)
	createTask("task-b", "order-b", taskstate.TaskStatusFailed, base.Add(time.Minute))
	createTask("task-c", "order-c", taskstate.TaskStatusSucceeded, base.Add(2*time.Minute))
	createTask("task-running", "order-running", taskstate.TaskStatusRunning, base)
	createOrder("order-a", "task-a", billingdto.BillingStatusReserved)
	createOrder("order-b", "task-b", billingdto.BillingStatusRunning)
	createOrder("order-c", "task-c", billingdto.BillingStatusSettled)
	createOrder("order-running", "task-running", billingdto.BillingStatusReserved)

	openIDs := billingrepository.OpenReconcileBillingOrderIDs(db)
	rows, err := store.ListBillingReconcileCandidates(openIDs, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != "task-a" {
		t.Fatalf("first page=%+v", rows)
	}
	next, err := store.ListBillingReconcileCandidates(openIDs, &BillingReconcileCursor{CreatedAt: rows[0].CreatedAt, ID: rows[0].ID}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(next) != 1 || next[0].ID != "task-b" {
		t.Fatalf("cursor page=%+v", next)
	}
}
