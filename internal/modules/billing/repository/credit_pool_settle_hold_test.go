package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
)

// 零预授权订单（FromPreferred/FromGeneral 均为 0）实际用量 > 0 时必须补扣，不得早退。
func TestSettlePoolHoldZeroHoldStillSupplements(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	userID := "u-zero-hold"
	if _, err := store.AddPoolAvailableWithLedger(userID, billingdto.CreditPoolGeneral, 1000, billingdto.CreditLedgerEntry{
		ID: "c-zero-seed", Type: billingdto.CreditLedgerAdminAdjust, Pool: string(billingdto.CreditPoolGeneral), Note: "seed",
	}); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name       string
		hold       PoolHold
		actual     int64
		wantAvail  int64
		wantReserv int64
	}{
		{"零预授权实际>0补扣", PoolHold{UserID: userID}, 300, 700, 0},
		{"零预授权实际=0不变", PoolHold{UserID: userID}, 0, 700, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := db.Transaction(func(tx *gorm.DB) error {
				_, err := settlePoolHoldInTx(tx, tc.hold, tc.actual, true)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			acc, err := store.GetOrCreateCreditAccount(userID)
			if err != nil {
				t.Fatal(err)
			}
			if acc.AvailableMicrocredits != tc.wantAvail || acc.ReservedMicrocredits != tc.wantReserv {
				t.Fatalf("available=%d reserved=%d, want %d/%d", acc.AvailableMicrocredits, acc.ReservedMicrocredits, tc.wantAvail, tc.wantReserv)
			}
		})
	}
}
