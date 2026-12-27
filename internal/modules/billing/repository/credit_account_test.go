package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
)

func TestPersonalCreditAccountCreationIsIdempotent(t *testing.T) {
	store := NewStore(testdb.OpenTestDB(t))
	accounts := make([]*billingdto.CreditAccount, 4)
	errs := make([]error, 4)
	var wg sync.WaitGroup
	for i := range accounts {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			accounts[index], errs[index] = store.GetOrCreateCreditAccount("concurrent-user")
		}(i)
	}
	wg.Wait()
	var count int64
	if err := store.DB().Model(&billingmodel.CreditAccount{}).Where("user_id = ?", "concurrent-user").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected one personal account, got %d", count)
	}
	for i, err := range errs {
		if err != nil {
			t.Fatalf("account %d: %v", i, err)
		}
		if accounts[i] == nil || accounts[i].ID != "personal:concurrent-user" || accounts[i].Kind != billingdto.CreditAccountPersonal {
			t.Fatalf("account %d = %#v", i, accounts[i])
		}
	}
}

func TestAddPoolAvailableWithLedgerRollsBackOnLedgerFailure(t *testing.T) {
	store := NewStore(testdb.OpenTestDB(t))
	account, err := store.AddPoolAvailable("ledger-user", billingdto.CreditPoolGeneral, 100)
	if err != nil {
		t.Fatal(err)
	}
	duplicate := billingmodel.CreditLedgerEntry{
		ID: "duplicate-ledger", UserID: "ledger-user", AccountID: account.ID, Type: billingdto.CreditLedgerAdminAdjust,
		AmountMicrocredits: 50, Pool: string(billingdto.CreditPoolGeneral), CreatedAt: "2026-01-01T00:00:00Z",
	}
	if err := store.DB().Create(&duplicate).Error; err != nil {
		t.Fatal(err)
	}
	_, err = store.AddPoolAvailableWithLedger("ledger-user", billingdto.CreditPoolGeneral, 75, billingdto.CreditLedgerEntry{
		ID: "duplicate-ledger", Type: billingdto.CreditLedgerAdminAdjust, Note: "rollback",
	})
	if err == nil {
		t.Fatal("expected duplicate ledger failure")
	}
	reloaded, err := store.GetOrCreateCreditAccount("ledger-user")
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.AvailableMicrocredits != 100 {
		t.Fatalf("balance changed after rollback: %d", reloaded.AvailableMicrocredits)
	}
}
