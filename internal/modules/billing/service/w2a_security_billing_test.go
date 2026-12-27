package service

import (
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/kernel"
)

// TestReserveBillingIgnoresContextTeamMembershipAndEnforcesExplicitAccount 验证 BLK-01 Service 级防线：
//   - req.Context["teamMembershipId"] 彻底失效，不能把扣款重定向到他人团队成员户；
//   - 显式传他人 BillingAccountID 返回 403 Forbidden；
//   - 显式传本人活跃团队成员户 BillingAccountID 可正常预占。
func TestReserveBillingIgnoresContextTeamMembershipAndEnforcesExplicitAccount(t *testing.T) {
	store := testdb.OpenTestDB(t)
	for _, uid := range []string{"u-owner", "u-victim", "u-attacker"} {
		if err := store.Exec("INSERT INTO users (id, username, role, status) VALUES (?, ?, 'user', 'active')", uid, uid).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Exec("INSERT INTO teams (id, name, owner_user_id, status, created_at, updated_at) VALUES ('team-sec', 'Sec', 'u-owner', 'active', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')").Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Exec("INSERT INTO team_memberships (id, team_id, user_id, role, status, created_at) VALUES ('tm-vic', 'team-sec', 'u-victim', 'member', 'active', '2026-01-01T00:00:00Z')").Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&billingmodel.CreditAccount{
		ID: "team_member:tm-vic", Kind: billingdto.CreditAccountTeamMember,
		TeamID: "team-sec", MembershipID: "tm-vic", AvailableMicrocredits: 10_000_000,
	}).Error; err != nil {
		t.Fatal(err)
	}
	seedPoolCredits(t, store, "u-attacker", billingdto.CreditPoolGeneral, 10_000_000)

	source := &billingdto.ChannelPricing{
		ChannelID: "ch1", ModelKey: "m1", Capability: "text", BillingMode: billingdto.BillingModeFixedRequest,
		PriceCurrency: billingdto.PriceCurrencyCredits, PriceVersion: 1,
		Tiers: []billingdto.ChannelPriceTier{{
			ID: "tier-1", BillingMode: billingdto.BillingModeFixedRequest,
			UnitPriceMicrocredits: 1_000_000, PriceConfigured: true, Enabled: true,
		}},
	}
	svc := NewPricing(store, PricingDeps{
		Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"ch1\x00m1": source}},
		Users:   defaultPricingUsers(),
	})

	// 1. 攻击者在 Context 中注入 teamMembershipId="tm-vic"，必须被忽略、只扣攻击者自己的个人户。
	order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
		UserID: "u-attacker", IdempotencyKey: "ctx-inject-1", ModelKey: "m1", Capability: "text",
		ChannelID: "ch1", PriceTierID: "tier-1", Quantity: 1,
		Context: map[string]string{"teamMembershipId": "tm-vic"},
	})
	if err != nil {
		t.Fatalf("reserve with ignored context key failed: %v", err)
	}
	if order.BillingAccountID != billingdto.PersonalAccountID("u-attacker") || order.MembershipID != "" {
		t.Fatalf("context teamMembershipId must not redirect billing account: %#v", order)
	}

	// 2. 攻击者显式传 BillingAccountID="team_member:tm-vic" 必须 403 Forbidden。
	_, err = svc.ReserveBillingForModel(ReserveBillingRequest{
		UserID: "u-attacker", BillingAccountID: "team_member:tm-vic",
		IdempotencyKey: "explicit-steal-1", ModelKey: "m1", Capability: "text",
		ChannelID: "ch1", PriceTierID: "tier-1", Quantity: 1,
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 403 {
		t.Fatalf("cross-account steal want 403, got %v", err)
	}

	// 被害人团队成员户分文未损。
	var victimAcc billingmodel.CreditAccount
	if err := store.First(&victimAcc, "id = ?", "team_member:tm-vic").Error; err != nil {
		t.Fatal(err)
	}
	if victimAcc.AvailableMicrocredits != 10_000_000 || victimAcc.ReservedMicrocredits != 0 {
		t.Fatalf("victim team account mutated: %#v", victimAcc)
	}

	// 3. 被害人本人显式传 BillingAccountID="team_member:tm-vic" 正常成功。
	ownOrder, err := svc.ReserveBillingForModel(ReserveBillingRequest{
		UserID: "u-victim", BillingAccountID: "team_member:tm-vic",
		IdempotencyKey: "own-team-1", ModelKey: "m1", Capability: "text",
		ChannelID: "ch1", PriceTierID: "tier-1", Quantity: 1,
	})
	if err != nil {
		t.Fatalf("owner team member reserve failed: %v", err)
	}
	if ownOrder.BillingAccountID != "team_member:tm-vic" || ownOrder.MembershipID != "tm-vic" {
		t.Fatalf("unexpected own team order: %#v", ownOrder)
	}
}

// TestRedeemCodeStrictRFC3339AndFailClosedBatchLookup 验证 HIGH-08：
//   - 创建批次时非空 ExpiresAt 必须为合法 RFC3339；
//   - 核销时若批次记录缺失（或查询失败）必须 fail-closed 拒绝，不能按 batch==nil 绕过 OnePerUser / 错充通用池；
//   - 核销时若数据库中卡密 ExpiresAt 为非法非空时间字符串必须 fail-closed 拒绝，不能当成永不过期放行。
func TestRedeemCodeStrictRFC3339AndFailClosedBatchLookup(t *testing.T) {
	store := testdb.OpenTestDB(t)
	admin := usersdto.Actor{ID: "admin-redeem", Role: "admin"}
	user := usersdto.Actor{ID: "u-redeem", Role: "user"}

	// 1. 创建批次时非法过期时间必须被拒。
	if _, err := AdminCreateRedeemBatch(store, admin, CreateRedeemBatchRequest{
		AmountMicrocredits: 1_000_000, Count: 1, ExpiresAt: "2026-12-31 23:59:59",
	}); err == nil {
		t.Fatal("non-RFC3339 ExpiresAt on create must be rejected")
	}

	// 合法 RFC3339 创建图片池限领批次。
	validExp := time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	created, err := AdminCreateRedeemBatch(store, admin, CreateRedeemBatchRequest{
		AmountMicrocredits: 1_000_000, Count: 2, OnePerUser: true,
		AllowedCapability: "image", ExpiresAt: validExp,
	})
	if err != nil {
		t.Fatalf("create valid batch: %v", err)
	}

	// 2. 卡密库中存在非法非空 ExpiresAt 时核销必须 fail-closed 拒绝。
	codeHash1 := HashRedeemCode(created.Codes[0])
	if err := store.Model(&billingmodel.RedeemCode{}).Where("code_hash = ?", codeHash1).Update("expires_at", "not-a-valid-time").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyRedeemCode(store, user, created.Codes[0], "127.0.0.1"); err == nil {
		t.Fatal("malformed code expires_at must fail closed on redeem")
	}

	// 3. 删除批次行模拟批次缺失：核销必须 fail-closed 拒绝，绝不能回退通用池放行。
	if err := store.Delete(&billingmodel.RedeemBatch{}, "id = ?", created.Batch.ID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyRedeemCode(store, user, created.Codes[1], "127.0.0.1"); err == nil {
		t.Fatal("missing batch must fail closed on redeem")
	}
	acc, err := billingrepository.NewStore(store).GetOrCreateCreditAccount(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if acc.AvailableMicrocredits != 0 || acc.ImageAvailableMicrocredits != 0 {
		t.Fatalf("failed redeem must not credit any pool: %#v", acc)
	}
}
