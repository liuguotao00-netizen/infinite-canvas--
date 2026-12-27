package paymentrules

import "testing"

func TestValidateFulfillOrder(t *testing.T) {
	cases := []struct {
		name    string
		order   FulfillOrder
		wantErr bool
	}{
		{
			name:  "storage valid",
			order: FulfillOrder{ProductKind: ProductKindStorage, AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY", StorageBytes: 1024},
		},
		{
			name:    "missing charge snapshot",
			order:   FulfillOrder{ProductKind: ProductKindStorage, AmountFen: 100, StorageBytes: 1024},
			wantErr: true,
		},
		{
			name:    "storage missing bytes",
			order:   FulfillOrder{ProductKind: ProductKindStorage, AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY"},
			wantErr: true,
		},
		{
			name:  "credits valid snapshot",
			order: FulfillOrder{ProductKind: ProductKindCredits, AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY", CreditsMicrocredits: 5_000_000},
		},
		{
			name:    "missing product kind rejected",
			order:   FulfillOrder{ProductKind: "", AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY", CreditsMicrocredits: 5_000_000},
			wantErr: true,
		},
		{
			name:    "unknown product kind rejected",
			order:   FulfillOrder{ProductKind: "legacy", AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY", CreditsMicrocredits: 5_000_000},
			wantErr: true,
		},
		{
			name:    "credits legacy whole field rejected",
			order:   FulfillOrder{ProductKind: ProductKindCredits, AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY"},
			wantErr: true,
		},
		{
			name:    "credits missing quantity",
			order:   FulfillOrder{ProductKind: ProductKindCredits, AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY"},
			wantErr: true,
		},
		{
			name:  "membership valid snapshot",
			order: FulfillOrder{ProductKind: ProductKindMembership, AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY", ProductSnapshotAt: "2026-01-01"},
		},
		{
			name:    "membership missing snapshot rejected",
			order:   FulfillOrder{ProductKind: ProductKindMembership, AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY"},
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateFulfillOrder(tc.order)
			if tc.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestValidateMembershipVersion(t *testing.T) {
	if err := ValidateMembershipVersion("2026-01-01", "2026-01-02"); err == nil {
		t.Fatal("expected version mismatch error")
	}
	if err := ValidateMembershipVersion("2026-01-01", "2026-01-01"); err != nil {
		t.Fatalf("same version should pass: %v", err)
	}
	if err := ValidateMembershipVersion("", "anything"); err == nil {
		t.Fatal("expected missing snapshot error")
	}
	if err := ValidateMembershipVersion("2026-01-01", ""); err == nil {
		t.Fatal("expected missing current version error")
	}
}

func TestMembershipCreditsMicrocredits(t *testing.T) {
	if got := MembershipCreditsMicrocredits(FulfillOrder{CreditsMicrocredits: 7}); got != 7 {
		t.Fatalf("micro credits = %d", got)
	}
	if got := MembershipCreditsMicrocredits(FulfillOrder{}); got != 0 {
		t.Fatalf("missing micro credits = %d", got)
	}
}

func TestConvertPaymentAmountRejectsEmptyCurrencyFailClosed(t *testing.T) {
	if _, _, err := ConvertPaymentAmount(100, "", "CNY", 0); err == nil {
		t.Fatal("empty source currency must fail closed")
	}
	if _, _, err := ConvertPaymentAmount(100, "CNY", "   ", 0); err == nil {
		t.Fatal("empty target currency must fail closed")
	}
	if _, _, err := ConvertPaymentAmount(100, "", "", 0); err == nil {
		t.Fatal("both empty currencies must fail closed")
	}
	if got, rate, err := ConvertPaymentAmount(100, "CNY", "CNY", 0); err != nil || got != 100 || rate != 0 {
		t.Fatalf("valid CNY->CNY got=(%d,%d,%v)", got, rate, err)
	}
}
