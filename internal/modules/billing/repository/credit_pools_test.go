package repository

import (
	"errors"
	"math"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	"mfncanvas/internal/platform/kernel"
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

// TestOverdrawnGeneralPoolAllowsPositiveTopupAndRefund 验证 BLK-02：
// 欠费透支 -1000 时，正向充值 +500 与退款/释放预占 +200 均无条件放行入账，同时仍拦截新增扣费消费。
func TestOverdrawnGeneralPoolAllowsPositiveTopupAndRefund(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	userID := "u-overdraft-recover"

	// 初始通用余额 300，预占两笔：orderA 100（稍后超额实结 1200 造成 -1000 欠费）、orderB 200（稍后失败退款 +200）。
	if _, err := store.AddPoolAvailableWithLedger(userID, billingdto.CreditPoolGeneral, 300, billingdto.CreditLedgerEntry{
		Type: billingdto.CreditLedgerAdminGrant, Note: "seed",
	}); err != nil {
		t.Fatal(err)
	}
	orderA, err := store.ReserveBillingOrder(&billingdto.BillingOrder{
		UserID: userID, IdempotencyKey: "od-a", RequestHash: "od-a",
		ModelKey: "m1", Pool: string(billingdto.CreditPoolGeneral), Capability: "text",
		ReservedAmountMicrocredits: 100, AmountMicrocredits: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	orderB, err := store.ReserveBillingOrder(&billingdto.BillingOrder{
		UserID: userID, IdempotencyKey: "od-b", RequestHash: "od-b",
		ModelKey: "m1", Pool: string(billingdto.CreditPoolGeneral), Capability: "text",
		ReservedAmountMicrocredits: 200, AmountMicrocredits: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	// orderA 实结 1100（预占 100 + 透支补扣 1000），通用池可用变为 -1000，保留 orderB 冻结 200。
	if _, err := store.SettleBillingAtomic(orderA.ID, func(_ *gorm.DB, o *billingdto.BillingOrder) (BillingSettlePatch, error) {
		return BillingSettlePatch{
			ActualMicro: 1100,
			Consume:     billingdto.CreditLedgerEntry{UserID: o.UserID, Type: billingdto.CreditLedgerConsume, Pool: o.Pool, Note: "超预占补扣形成 -1000 欠费"},
		}, nil
	}); err != nil {
		t.Fatalf("settle overdraft orderA: %v", err)
	}
	acc, err := store.GetOrCreateCreditAccount(userID)
	if err != nil || acc.AvailableMicrocredits != -1000 || acc.ReservedMicrocredits != 200 {
		t.Fatalf("expected (-1000, 200) after overdraft, got %#v err=%v", acc, err)
	}

	// 1. 欠费 -1000 时充值 +500 必须成功入账 → -500。
	acc, err = store.AddPoolAvailableWithLedger(userID, billingdto.CreditPoolGeneral, 500, billingdto.CreditLedgerEntry{
		Type: billingdto.CreditLedgerPaymentTopup, Note: "欠费充值 +500",
	})
	if err != nil {
		t.Fatalf("topup +500 while overdrawn must succeed, got %v", err)
	}
	if acc.AvailableMicrocredits != -500 {
		t.Fatalf("after +500 topup avail = %d, want -500", acc.AvailableMicrocredits)
	}

	// 2. 欠费 -500 时退款 orderB (+200) 必须成功入账 → -300，reserved 清零。
	if err := store.RefundBillingOrder(orderB.ID, "欠费期间失败退款 +200"); err != nil {
		t.Fatalf("refund +200 while overdrawn must succeed, got %v", err)
	}
	acc, err = store.GetOrCreateCreditAccount(userID)
	if err != nil || acc.AvailableMicrocredits != -300 || acc.ReservedMicrocredits != 0 {
		t.Fatalf("after +200 refund expected (-300, 0), got %#v err=%v", acc, err)
	}

	// 3. 仍欠费 -300 时发起新消费预占必须继续被拦截。
	if _, err := store.ReserveBillingOrder(&billingdto.BillingOrder{
		UserID: userID, IdempotencyKey: "od-deny", RequestHash: "od-deny",
		ModelKey: "m1", Pool: string(billingdto.CreditPoolGeneral), Capability: "text",
		ReservedAmountMicrocredits: 10, AmountMicrocredits: 10,
	}); err == nil {
		t.Fatal("new debit while overdrawn must still be rejected")
	}

	assertPoolLedgerConservation(t, db, userID)
}

// TestReserveBillingAtomicEnforcesAccountOwnership 验证 BLK-01：
// 任何非本人个人户的扣款账户都必须校验活跃团队成员归属权，彻底封堵跨账号盗刷他人个人户/团队池/他人团队成员户。
func TestReserveBillingAtomicEnforcesAccountOwnership(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	for _, uid := range []string{"u-owner", "u-victim", "u-attacker"} {
		if err := db.Exec("INSERT INTO users (id, username, role, status) VALUES (?, ?, 'user', 'active')", uid, uid).Error; err != nil {
			t.Fatal(err)
		}
	}
	// 构造团队、团队池、被害人活跃团队成员户及所有者个人户。
	if err := db.Exec("INSERT INTO teams (id, name, owner_user_id, status, created_at, updated_at) VALUES ('team-1', 'T', 'u-owner', 'active', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO team_memberships (id, team_id, user_id, role, status, created_at) VALUES ('tm-victim', 'team-1', 'u-victim', 'member', 'active', '2026-01-01T00:00:00Z')").Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range []billingmodel.CreditAccount{
		{ID: billingdto.PersonalAccountID("u-owner"), Kind: billingdto.CreditAccountPersonal, UserID: "u-owner", AvailableMicrocredits: 5000},
		{ID: "team_pool:team-1", Kind: billingdto.CreditAccountTeamPool, TeamID: "team-1", AvailableMicrocredits: 5000},
		{ID: "team_member:tm-victim", Kind: billingdto.CreditAccountTeamMember, TeamID: "team-1", MembershipID: "tm-victim", AvailableMicrocredits: 5000},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}

	assertForbidden := func(name, userID, accountID string) {
		t.Helper()
		_, err := store.ReserveBillingOrder(&billingdto.BillingOrder{
			UserID: userID, BillingAccountID: accountID, IdempotencyKey: "atk-" + name, RequestHash: "atk-" + name,
			ModelKey: "m1", Pool: string(billingdto.CreditPoolGeneral), Capability: "text",
			ReservedAmountMicrocredits: 1000, AmountMicrocredits: 1000,
		})
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 403 {
			t.Fatalf("%s: want 403 Forbidden, got err=%v", name, err)
		}
	}

	// 1. 攻击者企图盗刷他人团队成员户、他人个人户、团队总池、不存在账户均必须 403。
	assertForbidden("victim_team_member", "u-attacker", "team_member:tm-victim")
	assertForbidden("owner_personal", "u-attacker", billingdto.PersonalAccountID("u-owner"))
	assertForbidden("team_pool", "u-attacker", "team_pool:team-1")
	assertForbidden("owner_team_pool", "u-owner", "team_pool:team-1")
	assertForbidden("nonexistent", "u-attacker", "team_member:tm-ghost")

	// 确认被害人团队成员户分文未损。
	var victimAcc billingmodel.CreditAccount
	if err := db.First(&victimAcc, "id = ?", "team_member:tm-victim").Error; err != nil {
		t.Fatal(err)
	}
	if victimAcc.AvailableMicrocredits != 5000 || victimAcc.ReservedMicrocredits != 0 {
		t.Fatalf("victim account mutated by forbidden attempts: %#v", victimAcc)
	}

	// 2. 被害人本人使用自己活跃的团队成员户可以正常预占，并固化 TeamID 与 MembershipID。
	order, err := store.ReserveBillingOrder(&billingdto.BillingOrder{
		UserID: "u-victim", BillingAccountID: "team_member:tm-victim", IdempotencyKey: "legit-tm", RequestHash: "legit-tm",
		ModelKey: "m1", Pool: string(billingdto.CreditPoolGeneral), Capability: "text",
		ReservedAmountMicrocredits: 1000, AmountMicrocredits: 1000,
	})
	if err != nil {
		t.Fatalf("legitimate member reserve failed: %v", err)
	}
	if order.BillingAccountID != "team_member:tm-victim" || order.MembershipID != "tm-victim" || order.TeamID != "team-1" {
		t.Fatalf("unexpected team order attribution: %#v", order)
	}

	// 3. 成员资格失效后，即使本人也不得再扣团队成员户。
	if err := db.Exec("UPDATE team_memberships SET status = 'revoked' WHERE id = 'tm-victim'").Error; err != nil {
		t.Fatal(err)
	}
	assertForbidden("revoked_member", "u-victim", "team_member:tm-victim")
}
