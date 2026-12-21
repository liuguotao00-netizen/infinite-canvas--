package billingrules

import (
	"math"
	"testing"
)

func TestCreditAmountOverflowAndBounds(t *testing.T) {
	amount, err := CreditAmount(3, 4, 10_001)
	if err != nil || amount != 13 {
		t.Fatalf("amount=%d err=%v", amount, err)
	}
	if _, err := CreditAmount(math.MaxInt64, 2, 10_000); err == nil {
		t.Fatal("expected overflow error")
	}
	if _, err := CreditAmount(-1, 1, 10_000); err == nil {
		t.Fatal("negative unit must be rejected")
	}
	if _, err := CreditAmount(1, 1, 0); err == nil {
		t.Fatal("zero multiplier must be rejected")
	}
}

func TestCheckedInt64Helpers(t *testing.T) {
	if next, err := AddInt64(math.MaxInt64-1, 1); err != nil || next != math.MaxInt64 {
		t.Fatalf("add=%d err=%v", next, err)
	}
	if _, err := AddInt64(math.MaxInt64, 1); err == nil {
		t.Fatal("add overflow must fail")
	}
	if _, err := SubInt64(math.MinInt64, 1); err == nil {
		t.Fatal("sub overflow must fail")
	}
	if _, err := AddInt64Checked(1, math.MaxInt64, 1); err == nil {
		t.Fatal("multi add overflow must fail")
	}
}
