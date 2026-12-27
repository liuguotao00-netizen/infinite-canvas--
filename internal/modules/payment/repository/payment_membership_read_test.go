package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"
)

func TestActiveMembershipFromPaymentOrdersPropagatesDatabaseError(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC()

	group, endsAt, ok, err := store.ActiveMembershipFromPaymentOrders("u-none", now)
	if err != nil || ok || group != "" || endsAt != "" {
		t.Fatalf("no membership = (%q,%q,%v,%v), want empty inactive nil error", group, endsAt, ok, err)
	}
	if err := db.Exec("DROP TABLE payment_orders").Error; err != nil {
		t.Fatalf("drop payment_orders: %v", err)
	}
	if _, _, ok, err := store.ActiveMembershipFromPaymentOrders("u-none", now); err == nil || ok {
		t.Fatalf("database read failure must be returned explicitly, ok=%v err=%v", ok, err)
	}
}
