package repository

import (
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
)

func TestBillingTransitionAllowedMatrix(t *testing.T) {
	allowed := [][2]string{
		{billingdto.BillingStatusReserved, billingdto.BillingStatusRunning},
		{billingdto.BillingStatusReserved, billingdto.BillingStatusSettled},
		{billingdto.BillingStatusReserved, billingdto.BillingStatusRefunded},
		{billingdto.BillingStatusReserved, billingdto.BillingStatusUncertain},
		{billingdto.BillingStatusRunning, billingdto.BillingStatusSettled},
		{billingdto.BillingStatusRunning, billingdto.BillingStatusRefunded},
		{billingdto.BillingStatusRunning, billingdto.BillingStatusUncertain},
		{billingdto.BillingStatusUncertain, billingdto.BillingStatusSettled},
		{billingdto.BillingStatusUncertain, billingdto.BillingStatusRefunded},
		{billingdto.BillingStatusRefunded, billingdto.BillingStatusSettled},
		{billingdto.BillingStatusSettled, billingdto.BillingStatusSettled},
	}
	for _, pair := range allowed {
		if !BillingTransitionAllowed(pair[0], pair[1]) {
			t.Fatalf("expected allowed %s -> %s", pair[0], pair[1])
		}
	}
	denied := [][2]string{
		{billingdto.BillingStatusSettled, billingdto.BillingStatusRefunded},
		{billingdto.BillingStatusSettled, billingdto.BillingStatusUncertain},
		{billingdto.BillingStatusRefunded, billingdto.BillingStatusUncertain},
		{billingdto.BillingStatusUncertain, billingdto.BillingStatusRunning},
		{billingdto.BillingStatusRunning, billingdto.BillingStatusReserved},
	}
	for _, pair := range denied {
		if BillingTransitionAllowed(pair[0], pair[1]) {
			t.Fatalf("expected denied %s -> %s", pair[0], pair[1])
		}
	}
}

func TestTransitionBillingOrderRejectsIllegalPair(t *testing.T) {
	db := testdb.OpenTestDB(t)
	order := billingmodel.BillingOrder{ID: "bo-illegal", UserID: "u1", IdempotencyKey: "k-illegal", Status: billingdto.BillingStatusSettled, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	err := TransitionBillingOrderTx(db, order.ID, billingdto.BillingStatusSettled, billingdto.BillingStatusRefunded, nil)
	if !errors.Is(err, ErrBillingStateConflict) {
		t.Fatalf("illegal transition err=%v", err)
	}
}
