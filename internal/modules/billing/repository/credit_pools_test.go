package repository

import (
	"math"
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
)

func TestPoolDeltaOverflowChecks(t *testing.T) {
	account := &billingdto.CreditAccount{AvailableMicrocredits: math.MaxInt64}
	if err := applyPoolDelta(account, billingdto.CreditPoolGeneral, 1, 0); err == nil {
		t.Fatal("expected overflow error")
	}
	if account.AvailableMicrocredits != math.MaxInt64 {
		t.Fatalf("overflow mutated account: %d", account.AvailableMicrocredits)
	}
	account = &billingdto.CreditAccount{ImageAvailableMicrocredits: math.MinInt64 + 10}
	if err := applyPoolDelta(account, billingdto.CreditPoolImage, -100, 0); err == nil {
		t.Fatal("expected underflow error")
	}
	if account.ImageAvailableMicrocredits != math.MinInt64+10 {
		t.Fatalf("underflow mutated account: %d", account.ImageAvailableMicrocredits)
	}
	account = &billingdto.CreditAccount{AvailableMicrocredits: math.MaxInt64, ImageAvailableMicrocredits: 1, VideoAvailableMicrocredits: 1}
	if credits := AccountAvailableCredits(account); credits <= 0 {
		t.Fatalf("large balance should stay positive via big.Int, got %v", credits)
	}
}
