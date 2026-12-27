package team

import (
	"errors"
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
)

// 团队钱包当前不暴露 API，但数据模型与划转事务必须保持可运行，避免后续接入产品时出现功能退化。
func TestTeamWalletLifecycle(t *testing.T) {
	db := testdb.OpenTestDB(t)
	for _, id := range []string{"u-owner", "u-member", "u-other"} {
		if err := db.Exec("INSERT INTO users (id, username, role, status) VALUES (?, ?, 'user', 'active')", id, id).Error; err != nil {
			t.Fatalf("insert user %s: %v", id, err)
		}
	}
	if err := db.Create(&billingmodel.CreditAccount{
		ID: billingdto.PersonalAccountID("u-owner"), Kind: billingdto.CreditAccountPersonal, UserID: "u-owner", AvailableMicrocredits: 10_000_000,
	}).Error; err != nil {
		t.Fatalf("seed personal account: %v", err)
	}

	teamRecord, ownerMember, err := CreateTeam(db, "u-owner", "Demo Team")
	if err != nil {
		t.Fatalf("create team: %v", err)
	}
	if teamRecord.ID == "" || ownerMember.Role != TeamRoleOwner {
		t.Fatalf("unexpected team/member: %+v %+v", teamRecord, ownerMember)
	}

	teams, err := ListTeamsForUser(db, "u-owner")
	if err != nil || len(teams) != 1 {
		t.Fatalf("list teams: %v len=%d", err, len(teams))
	}
	member, err := AddTeamMember(db, teamRecord.ID, "u-owner", "u-member")
	if err != nil {
		t.Fatalf("add member: %v", err)
	}
	if _, err := AddTeamMember(db, teamRecord.ID, "u-other", "u-other"); !errors.Is(err, ErrTeamWalletForbidden) {
		t.Fatalf("non-owner add member should be forbidden, got %v", err)
	}
	if _, err := AddTeamMember(db, teamRecord.ID, "u-owner", "u-missing"); !errors.Is(err, ErrTeamWalletForbidden) {
		t.Fatalf("missing user should be forbidden, got %v", err)
	}
	if _, err := TeamMembershipForUser(db, teamRecord.ID, "u-other"); !errors.Is(err, ErrTeamWalletForbidden) {
		t.Fatalf("non-member lookup should be forbidden, got %v", err)
	}

	if _, err := TransferTeamCredits(db, "u-owner", teamRecord.ID, ownerMember.ID, "fund", 6_000_000, "fund-1"); err != nil {
		t.Fatalf("fund pool: %v", err)
	}
	// 幂等键重放返回同一划转，不同金额复用同一键必须冲突。
	replay, err := TransferTeamCredits(db, "u-owner", teamRecord.ID, ownerMember.ID, "fund", 6_000_000, "fund-1")
	if err != nil || replay.AmountMicrocredits != 6_000_000 {
		t.Fatalf("idempotent replay: %v %+v", err, replay)
	}
	if _, err := TransferTeamCredits(db, "u-owner", teamRecord.ID, ownerMember.ID, "fund", 5_000_000, "fund-1"); !errors.Is(err, ErrTeamWalletConflict) {
		t.Fatalf("conflicting idempotency key: %v", err)
	}
	if _, err := TransferTeamCredits(db, "u-owner", teamRecord.ID, member.ID, "allocate", 2_000_000, "alloc-1"); err != nil {
		t.Fatalf("allocate member: %v", err)
	}
	if _, err := TransferTeamCredits(db, "u-owner", teamRecord.ID, member.ID, "allocate", 20_000_000, "alloc-2"); !errors.Is(err, ErrTeamWalletAmount) {
		t.Fatalf("overdraw should fail, got %v", err)
	}
	if _, err := TransferTeamCredits(db, "u-owner", teamRecord.ID, member.ID, "reclaim", 1_000_000, "reclaim-1"); err != nil {
		t.Fatalf("reclaim member: %v", err)
	}
	if _, err := TransferTeamCredits(db, "u-owner", teamRecord.ID, ownerMember.ID, "withdraw", 4_000_000, "withdraw-1"); err != nil {
		t.Fatalf("withdraw pool: %v", err)
	}

	ownerView, err := TeamWallet(db, ownerMember, true)
	if err != nil {
		t.Fatalf("owner wallet: %v", err)
	}
	if ownerView.Pool == nil || ownerView.Pool.AvailableMicrocredits != 1_000_000 || len(ownerView.Members) != 2 {
		t.Fatalf("unexpected owner wallet: %+v", ownerView)
	}
	memberView, err := TeamWallet(db, member, false)
	if err != nil {
		t.Fatalf("member wallet: %v", err)
	}
	if memberView.Pool != nil || memberView.MyAccount.AvailableMicrocredits != 1_000_000 {
		t.Fatalf("unexpected member wallet: %+v", memberView)
	}
	var personal billingmodel.CreditAccount
	if err := db.First(&personal, "id = ?", billingdto.PersonalAccountID("u-owner")).Error; err != nil {
		t.Fatalf("read personal account: %v", err)
	}
	if personal.AvailableMicrocredits != 8_000_000 {
		t.Fatalf("personal balance = %d, want 8000000", personal.AvailableMicrocredits)
	}

	// MED-01：验证双边账本流水：4 笔划转共写入 8 条流水，每个账户独立满足 prev + delta == after 且归属 user_id 正确。
	var ledgers []billingmodel.CreditLedgerEntry
	if err := db.Where("type = ?", billingdto.CreditLedgerTeamTransfer).Order("created_at ASC, id ASC").Find(&ledgers).Error; err != nil {
		t.Fatalf("query team ledgers: %v", err)
	}
	if len(ledgers) != 8 {
		t.Fatalf("expected 8 double-entry ledger rows for 4 transfers, got %d", len(ledgers))
	}
	byAccount := map[string][]billingmodel.CreditLedgerEntry{}
	for _, row := range ledgers {
		byAccount[row.AccountID] = append(byAccount[row.AccountID], row)
	}
	memberAccID := TeamMemberAccountID(member.ID)
	if len(byAccount[memberAccID]) != 2 {
		t.Fatalf("expected 2 ledger rows on member account %s, got %d", memberAccID, len(byAccount[memberAccID]))
	}
	for _, row := range byAccount[memberAccID] {
		if row.UserID != "u-member" {
			t.Fatalf("member account ledger user_id = %q, want u-member", row.UserID)
		}
	}
	// 校验每个账户按版本号顺序的余额演进：personal 起初 10_000_000，pool 和 member 起初 0。
	initialByAccount := map[string]int64{
		billingdto.PersonalAccountID("u-owner"): 10_000_000,
		TeamPoolAccountID(teamRecord.ID):        0,
		memberAccID:                             0,
	}
	for accID, rows := range byAccount {
		bal := initialByAccount[accID]
		for i, row := range rows {
			if row.AmountMicrocredits != row.AvailableDeltaMicrocredits {
				t.Fatalf("account %s row[%d] amount=%d != delta=%d", accID, i, row.AmountMicrocredits, row.AvailableDeltaMicrocredits)
			}
			bal += row.AvailableDeltaMicrocredits
			if row.AvailableAfterMicrocredits != bal {
				t.Fatalf("account %s row[%d] conservation broken: want %d got %d", accID, i, bal, row.AvailableAfterMicrocredits)
			}
		}
	}
}

// TestTransferTeamCreditsConcurrentBidirectionalNoDeadlock 验证双向并发划转
// （fund/withdraw 与 allocate/reclaim 同时并发）按 account_id 字典序加锁，不发生 AB-BA 死锁且总额严格守恒。
func TestTransferTeamCreditsConcurrentBidirectionalNoDeadlock(t *testing.T) {
	db := testdb.OpenTestDB(t)
	for _, id := range []string{"u-owner-race", "u-member-race"} {
		if err := db.Exec("INSERT INTO users (id, username, role, status) VALUES (?, ?, 'user', 'active')", id, id).Error; err != nil {
			t.Fatalf("insert user %s: %v", id, err)
		}
	}
	const initialTotal int64 = 30_000_000
	if err := db.Create(&billingmodel.CreditAccount{
		ID: billingdto.PersonalAccountID("u-owner-race"), Kind: billingdto.CreditAccountPersonal,
		UserID: "u-owner-race", AvailableMicrocredits: initialTotal,
	}).Error; err != nil {
		t.Fatalf("seed personal: %v", err)
	}
	teamRecord, ownerMember, err := CreateTeam(db, "u-owner-race", "Concurrent Team")
	if err != nil {
		t.Fatalf("create team: %v", err)
	}
	member, err := AddTeamMember(db, teamRecord.ID, "u-owner-race", "u-member-race")
	if err != nil {
		t.Fatalf("add member: %v", err)
	}
	if _, err := TransferTeamCredits(db, "u-owner-race", teamRecord.ID, ownerMember.ID, "fund", 20_000_000, "seed-fund"); err != nil {
		t.Fatalf("seed fund: %v", err)
	}
	if _, err := TransferTeamCredits(db, "u-owner-race", teamRecord.ID, member.ID, "allocate", 10_000_000, "seed-alloc"); err != nil {
		t.Fatalf("seed allocate: %v", err)
	}

	const iterations = 15
	ops := []struct {
		op   string
		mem  string
		step int64
	}{
		{"fund", ownerMember.ID, 100_000},
		{"withdraw", ownerMember.ID, 100_000},
		{"allocate", member.ID, 100_000},
		{"reclaim", member.ID, 100_000},
	}

	var wg sync.WaitGroup
	errCh := make(chan error, len(ops)*iterations)
	for _, item := range ops {
		item := item
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				key := fmt.Sprintf("%s-%d", item.op, i)
				if _, txErr := TransferTeamCredits(db, "u-owner-race", teamRecord.ID, item.mem, item.op, item.step, key); txErr != nil {
					errCh <- fmt.Errorf("%s #%d failed: %w", item.op, i, txErr)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for txErr := range errCh {
		t.Fatal(txErr)
	}

	var personal, pool, memberAcc billingmodel.CreditAccount
	if err := db.First(&personal, "id = ?", billingdto.PersonalAccountID("u-owner-race")).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&pool, "id = ?", TeamPoolAccountID(teamRecord.ID)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&memberAcc, "id = ?", TeamMemberAccountID(member.ID)).Error; err != nil {
		t.Fatal(err)
	}
	gotTotal := personal.AvailableMicrocredits + pool.AvailableMicrocredits + memberAcc.AvailableMicrocredits
	if gotTotal != initialTotal {
		t.Fatalf("total credits drifted: personal=%d pool=%d member=%d sum=%d want=%d",
			personal.AvailableMicrocredits, pool.AvailableMicrocredits, memberAcc.AvailableMicrocredits, gotTotal, initialTotal)
	}
}
