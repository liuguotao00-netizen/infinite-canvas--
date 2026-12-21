package service

import (
	"errors"
	"testing"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/database"
)

func TestReviewPathsRequireTaskSnapshotPort(t *testing.T) {
	store := database.OpenTestDB(t)
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	if _, err := ListAdminBillingOrders(store, func(db *gorm.DB, _ bool) *gorm.DB { return db }, nil, "review", "", 1, 20); err == nil {
		t.Fatal("list must fail without snapshot port")
	}
	if _, err := ReconcileBillingOrder(store, admin, "missing", AdminReconcileBillingRequest{ReviewVersion: "v", Note: "n"}, nil); err == nil {
		t.Fatal("reconcile must fail without snapshot port")
	}
}

func TestReviewSnapshotReadFailureIsExplicit(t *testing.T) {
	store := database.OpenTestDB(t)
	order := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u1", IdempotencyKey: "k-snap-fail", ReservedAmountMicrocredits: 400, RequestHash: "h-snap-fail", TaskID: "task-snap-fail",
	}, 400)
	if err := MarkBillingUncertain(store, order.ID, "待核对"); err != nil {
		t.Fatal(err)
	}
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}
	_, err := ReconcileBillingOrder(store, admin, order.ID, AdminReconcileBillingRequest{ReviewVersion: "v", Note: "读取失败"}, failingTaskSnapshots{err: errors.New("snapshot unavailable")})
	if err == nil {
		t.Fatal("snapshot read failure must surface")
	}
}
