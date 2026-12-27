package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// P0-2：provider_cancel_status=requested 由 provider-cancellation worker 独占收敛，billing-reconcile 不得抢先。
func TestBillingReconcileSkipsProviderCancelRequested(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now()
	for _, item := range []struct {
		id     string
		cancel taskstate.ProviderCancelStatus
	}{{"t-plain", ""}, {"t-requested", taskstate.ProviderCancelStatusRequested}} {
		task := generationdto.Task{
			ID: item.id, UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusCancelled,
			BillingOrderID: "order-" + item.id, ProviderCancelStatus: item.cancel, RouteRun: 1, CreatedAt: now,
		}
		if err := store.CreateTask(&task); err != nil {
			t.Fatal(err)
		}
	}
	open := db.Raw("SELECT 'order-t-plain' UNION SELECT 'order-t-requested'")
	rows, err := store.ListBillingReconcileCandidates(open, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != "t-plain" {
		t.Fatalf("candidates=%+v, want only t-plain", rows)
	}
	// 锁行后二次校验：requested 任务即使被列表漏过也不得被对账租约领取。
	if err := db.Transaction(func(tx *gorm.DB) error {
		locked, lockErr := store.LockTaskForBillingReconcile(tx, "t-requested", "owner")
		if lockErr != nil || locked != nil {
			t.Fatalf("locked=%+v err=%v", locked, lockErr)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
