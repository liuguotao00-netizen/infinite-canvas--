package service

import (
	"errors"
	"math"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/kernel"
)

func TestAdminAdjustPoolCreditsNeverSpillsIntoGeneralPool(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := billingrepository.NewStore(store)
	if _, err := repo.AddPoolAvailableWithLedger("u-adjust", billingdto.CreditPoolGeneral, 1000, billingdto.CreditLedgerEntry{
		ID: "seed-general", Type: billingdto.CreditLedgerAdminAdjust, Pool: string(billingdto.CreditPoolGeneral), Note: "seed",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AddPoolAvailableWithLedger("u-adjust", billingdto.CreditPoolImage, 500, billingdto.CreditLedgerEntry{
		ID: "seed-image", Type: billingdto.CreditLedgerAdminAdjust, Pool: string(billingdto.CreditPoolImage), Note: "seed",
	}); err != nil {
		t.Fatal(err)
	}
	lookup := func(id string) (string, bool, error) { return id, id == "u-adjust", nil }
	admin := usersdto.Actor{ID: "admin-adjust", Role: "admin"}

	if _, err := AdminAdjustUserPoolCredits(store, lookup, admin, "u-adjust", billingdto.CreditPoolImage, -600, "超扣图片池"); err == nil {
		t.Fatal("image pool overdraft must be rejected")
	}
	account, err := repo.GetOrCreateCreditAccount("u-adjust")
	if err != nil {
		t.Fatal(err)
	}
	if account.AvailableMicrocredits != 1000 || account.ImageAvailableMicrocredits != 500 {
		t.Fatalf("failed exact deduction mutated pools: general=%d image=%d", account.AvailableMicrocredits, account.ImageAvailableMicrocredits)
	}
	if _, err := AdminAdjustUserPoolCredits(store, lookup, admin, "u-adjust", billingdto.CreditPoolImage, -300, "扣减图片池"); err != nil {
		t.Fatalf("exact image deduction: %v", err)
	}
	account, err = repo.GetOrCreateCreditAccount("u-adjust")
	if err != nil {
		t.Fatal(err)
	}
	if account.AvailableMicrocredits != 1000 || account.ImageAvailableMicrocredits != 200 {
		t.Fatalf("unexpected post-deduction pools: general=%d image=%d", account.AvailableMicrocredits, account.ImageAvailableMicrocredits)
	}
	var auditCount int64
	if err := store.Table("admin_audit_events").Where("action = ? AND target_id = ?", "user.credits.adjust", "u-adjust").Count(&auditCount).Error; err != nil || auditCount != 1 {
		t.Fatalf("audit rows = %d err=%v, want 1 (failed adjustment must rollback audit)", auditCount, err)
	}
}

func TestAdminAdjustUserPoolCreditsGuardsMinInt64AndIdempotencyKey(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := billingrepository.NewStore(store)
	lookup := func(id string) (string, bool, error) { return id, id == "u-idem", nil }
	admin := usersdto.Actor{ID: "admin-adjust", Role: "admin"}

	// MED-02：拦截 math.MinInt64 防止 -amountMicro 取反溢出绕过扣减检查。
	if _, err := AdminAdjustUserPoolCredits(store, lookup, admin, "u-idem", billingdto.CreditPoolGeneral, math.MinInt64, "极端负数"); err == nil {
		t.Fatal("math.MinInt64 must be rejected")
	}

	// 首次携带幂等键调账 +500。
	first, err := AdminAdjustUserPoolCredits(store, lookup, admin, "u-idem", billingdto.CreditPoolGeneral, 500, "人工补偿", "req-adjust-001")
	if err != nil {
		t.Fatalf("first adjust: %v", err)
	}
	if first.Account.AvailableMicrocredits != 500 {
		t.Fatalf("after first adjust avail = %d, want 500", first.Account.AvailableMicrocredits)
	}

	// 同幂等键同参数重放（防双击重复入账）：余额不变、审计不重复增加。
	replay, err := AdminAdjustUserPoolCredits(store, lookup, admin, "u-idem", billingdto.CreditPoolGeneral, 500, "人工补偿", "req-adjust-001")
	if err != nil {
		t.Fatalf("idempotent replay: %v", err)
	}
	if replay.Account.AvailableMicrocredits != 500 {
		t.Fatalf("after replay avail = %d, want 500", replay.Account.AvailableMicrocredits)
	}

	// 同幂等键不同金额必须返回 409 冲突。
	_, conflictErr := AdminAdjustUserPoolCredits(store, lookup, admin, "u-idem", billingdto.CreditPoolGeneral, 800, "篡改金额", "req-adjust-001")
	var appErr *kernel.AppError
	if !errors.As(conflictErr, &appErr) || appErr.Status != 409 {
		t.Fatalf("conflicting idempotency key want 409, got %v", conflictErr)
	}

	acc, err := repo.GetOrCreateCreditAccount("u-idem")
	if err != nil || acc.AvailableMicrocredits != 500 {
		t.Fatalf("final account = %#v err=%v", acc, err)
	}
	var auditCount int64
	if err := store.Table("admin_audit_events").Where("action = ? AND target_id = ?", "user.credits.adjust", "u-idem").Count(&auditCount).Error; err != nil || auditCount != 1 {
		t.Fatalf("audit rows = %d err=%v, want 1", auditCount, err)
	}
}
