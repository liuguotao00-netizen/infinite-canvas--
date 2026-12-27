package repository

import (
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	kernel "mfncanvas/internal/platform/kernel"
)

func TestDeductExactPoolCreditsDoesNotFallbackToGeneralAndRecordsPoolBalance(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	userID := "u-exact-pool"

	// 通用池 500，图片池 100。
	if _, err := store.AddPoolAvailableWithLedger(userID, billingdto.CreditPoolGeneral, 500, billingdto.CreditLedgerEntry{
		ID: "c-add-gen", Type: billingdto.CreditLedgerAdminAdjust, Pool: string(billingdto.CreditPoolGeneral), Note: "seed general",
	}); err != nil {
		t.Fatalf("seed general: %v", err)
	}
	if _, err := store.AddPoolAvailableWithLedger(userID, billingdto.CreditPoolImage, 100, billingdto.CreditLedgerEntry{
		ID: "c-add-img", Type: billingdto.CreditLedgerAdminAdjust, Pool: string(billingdto.CreditPoolImage), Note: "seed image",
	}); err != nil {
		t.Fatalf("seed image: %v", err)
	}

	// 管理员扣减图片池 200：余额不足必须拒绝，绝不可串扣通用池。
	if _, err := store.DeductExactPoolCreditsWithLedger(userID, billingdto.CreditPoolImage, 200, billingdto.CreditLedgerEntry{
		ID: "c-deduct-fail", Type: billingdto.CreditLedgerAdminAdjust, Pool: string(billingdto.CreditPoolImage), Note: "over deduct",
	}); err == nil {
		t.Fatal("expected exact pool deduction to fail when image pool is insufficient")
	}
	acc, err := store.GetOrCreateCreditAccount(userID)
	if err != nil {
		t.Fatalf("get account: %v", err)
	}
	if acc.AvailableMicrocredits != 500 || acc.ImageAvailableMicrocredits != 100 {
		t.Fatalf("failed deduction mutated balances: general=%d image=%d", acc.AvailableMicrocredits, acc.ImageAvailableMicrocredits)
	}

	// 扣减图片池 60：成功，且账本 AvailableAfterMicrocredits 应记录图片池剩余 40（而非通用池 500）。
	acc, err = store.DeductExactPoolCreditsWithLedger(userID, billingdto.CreditPoolImage, 60, billingdto.CreditLedgerEntry{
		ID: "c-deduct-ok", Type: billingdto.CreditLedgerAdminAdjust, Pool: string(billingdto.CreditPoolImage), Note: "deduct image",
	})
	if err != nil {
		t.Fatalf("deduct image 60: %v", err)
	}
	if acc.AvailableMicrocredits != 500 || acc.ImageAvailableMicrocredits != 40 {
		t.Fatalf("unexpected balances after deduct: general=%d image=%d", acc.AvailableMicrocredits, acc.ImageAvailableMicrocredits)
	}
	var ledger billingmodel.CreditLedgerEntry
	if err := db.First(&ledger, "id = ?", "c-deduct-ok").Error; err != nil {
		t.Fatalf("load ledger: %v", err)
	}
	if ledger.AvailableAfterMicrocredits != 40 {
		t.Fatalf("expected image pool AvailableAfterMicrocredits=40, got %d", ledger.AvailableAfterMicrocredits)
	}
}

func TestRedeemCodeAtomicConcurrentOnePerUser(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)
	batch := billingdto.RedeemBatch{
		ID: "rdb-once", AmountMicrocredits: 1000, Count: 2, OnePerUser: true, CreatedAt: nowStr,
	}
	codes := []billingmodel.RedeemCode{
		{ID: "rdc-1", BatchID: batch.ID, CodeHash: "hash-code-1", CodeSuffix: "0001", AmountMicrocredits: 1000, Status: billingdto.RedeemCodeUnused, CreatedAt: nowStr},
		{ID: "rdc-2", BatchID: batch.ID, CodeHash: "hash-code-2", CodeSuffix: "0002", AmountMicrocredits: 1000, Status: billingdto.RedeemCodeUnused, CreatedAt: nowStr},
	}
	if err := store.CreateRedeemBatch(&batch, codes); err != nil {
		t.Fatalf("create batch: %v", err)
	}

	userID := "u-redeem-race"
	var wg sync.WaitGroup
	errs := make([]error, 2)
	hashes := []string{"hash-code-1", "hash-code-2"}
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			_, _, errs[idx] = store.RedeemCodeAtomic(hashes[idx], userID, "127.0.0.1", true, batch.ID, now, billingdto.CreditPoolGeneral, billingdto.CreditLedgerEntry{
				ID: kernel.PrefixedID("credit"),
			})
		}(i)
	}
	close(start)
	wg.Wait()

	successCount := 0
	onceErrCount := 0
	for _, err := range errs {
		if err == nil {
			successCount++
		} else if errors.Is(err, ErrRedeemBatchOnce) {
			onceErrCount++
		}
	}
	if successCount != 1 || onceErrCount != 1 {
		t.Fatalf("expected exactly 1 success and 1 ErrRedeemBatchOnce, got success=%d once=%d errs=%v", successCount, onceErrCount, errs)
	}
}

func TestRedeemCodeAtomicConcurrentSameCodeAcrossUsersOnlyOnce(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)
	batch := billingdto.RedeemBatch{ID: "rdb-same-code", AmountMicrocredits: 2000, Count: 1, OnePerUser: false, CreatedAt: nowStr}
	codes := []billingmodel.RedeemCode{
		{ID: "rdc-same-1", BatchID: batch.ID, CodeHash: "hash-same-code", CodeSuffix: "9999", AmountMicrocredits: 2000, Status: billingdto.RedeemCodeUnused, CreatedAt: nowStr},
	}
	if err := store.CreateRedeemBatch(&batch, codes); err != nil {
		t.Fatalf("create batch: %v", err)
	}
	users := []string{"u-redeem-a", "u-redeem-b"}
	var wg sync.WaitGroup
	errs := make([]error, len(users))
	start := make(chan struct{})
	for i, userID := range users {
		wg.Add(1)
		go func(idx int, uid string) {
			defer wg.Done()
			<-start
			_, _, errs[idx] = store.RedeemCodeAtomic("hash-same-code", uid, "127.0.0.1", false, batch.ID, now, billingdto.CreditPoolGeneral, billingdto.CreditLedgerEntry{
				ID: kernel.PrefixedID("credit"),
			})
		}(i, userID)
	}
	close(start)
	wg.Wait()
	successCount, usedCount := 0, 0
	for _, err := range errs {
		if err == nil {
			successCount++
		} else if errors.Is(err, ErrRedeemUsed) {
			usedCount++
		} else {
			t.Fatalf("unexpected redeem error: %v", err)
		}
	}
	if successCount != 1 || usedCount != 1 {
		t.Fatalf("same code must redeem once across concurrent users: success=%d used=%d errs=%v", successCount, usedCount, errs)
	}
	var ledgerCount int64
	if err := db.Model(&billingmodel.CreditLedgerEntry{}).Where("redeem_code_id = ?", "rdc-same-1").Count(&ledgerCount).Error; err != nil || ledgerCount != 1 {
		t.Fatalf("redeem ledger rows = %d err=%v, want 1", ledgerCount, err)
	}
}
