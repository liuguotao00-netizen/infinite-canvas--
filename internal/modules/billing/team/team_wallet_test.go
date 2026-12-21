package team

import (
	"errors"
	"testing"

	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/platform/database"
)

// 团队钱包当前不暴露 API，但数据模型与划转事务必须保持可运行，避免后续接入产品时出现功能退化。
func TestTeamWalletLifecycle(t *testing.T) {
	db := database.OpenTestDB(t)
	for _, id := range []string{"u-owner", "u-member", "u-other"} {
		if err := db.Exec("INSERT INTO users (id, username, role, status) VALUES (?, ?, 'user', 'active')", id, id).Error; err != nil {
			t.Fatalf("insert user %s: %v", id, err)
		}
	}
	if err := db.Create(&billingdto.CreditAccount{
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
	var personal billingdto.CreditAccount
	if err := db.First(&personal, "id = ?", billingdto.PersonalAccountID("u-owner")).Error; err != nil {
		t.Fatalf("read personal account: %v", err)
	}
	if personal.AvailableMicrocredits != 8_000_000 {
		t.Fatalf("personal balance = %d, want 8000000", personal.AvailableMicrocredits)
	}
}
