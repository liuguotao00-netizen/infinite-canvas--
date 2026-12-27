package service

import (
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/billingrules"
)

// TestS3PerSecondReferenceVideoSettleBillingReadsOrderSeconds 验证 RC-04：
// per_second + ReferenceVideoBilled=true 的订单经 SettleBilling 结算时唯一读取 order.ReferenceVideoSeconds 并成功 settled。
func TestS3PerSecondReferenceVideoSettleBillingReadsOrderSeconds(t *testing.T) {
	store := testdb.OpenTestDB(t)
	source := videoChargeChannelPricing("chA", "v-ref-settle", "tier-ref", billingdto.BillingModePerSecond, 2_000_000, 1_000_000)
	source.ReferenceVideoBilling = true
	source.Tiers[0].ReferenceVideoUnitPriceMicrocredits = 3_000_000
	source.Tiers[0].CostPricing.ReferenceVideoUnitPriceMicrocredits = 2_000_000
	svc := NewPricing(store, PricingDeps{
		Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"chA\x00v-ref-settle": source}},
		Users:   defaultPricingUsers(),
	})
	seedChargeCredits(t, store, "u1", 100_000_000)

	order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
		UserID: "u1", IdempotencyKey: "s3-ref-settle", ModelKey: "v-ref-settle", Capability: "video",
		ChannelID: "chA", PriceTierID: "tier-ref", Quantity: 5, Context: map[string]string{"videoSeconds": "5"},
		ReferenceVideoCount: 1, ReferenceVideoSeconds: 3, TaskID: "task-s3-ref",
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	// (5 + 3) * 3_000_000 = 24_000_000
	if order.ReservedAmountMicrocredits != 24_000_000 || order.ReferenceVideoSeconds != 3 || !order.ReferenceVideoBilled {
		t.Fatalf("unexpected reserved order: %+v", order)
	}

	sources := SettlementSources{
		VideoSeconds: func(_ *gorm.DB, _, _ string) (int64, error) { return 5, nil },
	}
	if err := sources.SettleBilling(store, order.ID, "provider-ref-1"); err != nil {
		t.Fatalf("SettleBilling failed: %v", err)
	}
	stored, err := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != billingdto.BillingStatusSettled || stored.ActualAmountMicrocredits != 24_000_000 || stored.Quantity != 8 {
		t.Fatalf("settled order = %+v, want settled amount=24000000 qty=8", stored)
	}
}

// TestS3RestoreRefundedOrderChargeInTxChargesAndRejectsInsufficientBalance 验证 RC-06：
// 恢复已退款作品勾选 charge=true 复用唯一补扣逻辑真实扣款、写流水与审计；余额不足明确报错绝不白送。
func TestS3RestoreRefundedOrderChargeInTxChargesAndRejectsInsufficientBalance(t *testing.T) {
	store := testdb.OpenTestDB(t)
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}

	// 1. 余额充足：真实 CAS 补扣、写流水与管理员审计。
	orderOK := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u-ok", IdempotencyKey: "s3-restore-ok", BillingMode: billingdto.BillingModeFixedRequest,
		ReservedAmountMicrocredits: 1000, ChargeLimitSet: true, ChargeLimitMicrocredits: 1000, RequestHash: "h-ok",
	}, 1500)
	if err := finalizeOutcome(t, store, orderOK.ID, billingdto.TaskSettlementOutcome{Status: billingdto.TaskOutcomeFailed, Reason: "先退款"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		if err := LockTaskSettlementAccountInTx(tx, orderOK.ID); err != nil {
			return err
		}
		_, err := RestoreRefundedOrderChargeInTx(tx, admin, orderOK.ID, AdminSettlementEvidenceRequest{
			AmountMicrocredits: 1000, Note: "恢复已退款作品并补扣", ProviderRequestID: "prov-ok",
		})
		return err
	}); err != nil {
		t.Fatalf("restore charge with sufficient balance failed: %v", err)
	}
	storedOK, _ := billingrepository.NewStore(store).GetBillingOrder(orderOK.ID)
	if storedOK.Status != billingdto.BillingStatusSettled || storedOK.ActualAmountMicrocredits != 1000 {
		t.Fatalf("storedOK = %+v", storedOK)
	}
	if acc := orderAccount(t, store, "u-ok"); acc.AvailableMicrocredits != 500 || acc.ReservedMicrocredits != 0 {
		t.Fatalf("acc u-ok = %+v, want avail=500 reserved=0", acc)
	}
	var auditCount int64
	if err := store.Model(&audit.AdminAuditEvent{}).Where("action = ? AND target_id = ?", "billing_order.restore_refunded", orderOK.ID).Count(&auditCount).Error; err != nil || auditCount != 1 {
		t.Fatalf("auditCount=%d err=%v", auditCount, err)
	}

	// 2. 余额不足：必须明确报错，事务回滚，账单维持 refunded，绝不透支或白送。
	orderLow := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u-low", IdempotencyKey: "s3-restore-low", BillingMode: billingdto.BillingModeFixedRequest,
		ReservedAmountMicrocredits: 1000, ChargeLimitSet: true, ChargeLimitMicrocredits: 1000, RequestHash: "h-low",
	}, 1000)
	if err := finalizeOutcome(t, store, orderLow.ID, billingdto.TaskSettlementOutcome{Status: billingdto.TaskOutcomeFailed, Reason: "先退款"}); err != nil {
		t.Fatal(err)
	}
	// 模拟用户把退回的 1000 花掉 800，只剩 200。
	if _, err := billingrepository.NewStore(store).ConsumePoolCreditsWithLedger("u-low", billingdto.CreditPoolGeneral, 800, billingdto.CreditLedgerEntry{
		Type: billingdto.CreditLedgerConsume, Note: "其他消费",
	}); err != nil {
		t.Fatal(err)
	}
	err := store.Transaction(func(tx *gorm.DB) error {
		if err := LockTaskSettlementAccountInTx(tx, orderLow.ID); err != nil {
			return err
		}
		_, err := RestoreRefundedOrderChargeInTx(tx, admin, orderLow.ID, AdminSettlementEvidenceRequest{
			AmountMicrocredits: 1000, Note: "余额不足补扣应失败",
		})
		return err
	})
	if err == nil {
		t.Fatal("expected insufficient balance error on restore charge, got nil")
	}
	storedLow, _ := billingrepository.NewStore(store).GetBillingOrder(orderLow.ID)
	if storedLow.Status != billingdto.BillingStatusRefunded {
		t.Fatalf("insufficient balance must keep order refunded, got %+v", storedLow)
	}
	if acc := orderAccount(t, store, "u-low"); acc.AvailableMicrocredits != 200 {
		t.Fatalf("insufficient balance must not overdraft, avail=%d want 200", acc.AvailableMicrocredits)
	}
}

// TestS3TokenUncertainManualSettlementAllowsTrueUsageWithinLimit 验证 RC-06：
// Token uncertain 账单人工核定放宽估算预占限制，受正数 ChargeLimit 或 MaxManualTokenSettlementMicrocredits 安全上限约束。
func TestS3TokenUncertainManualSettlementAllowsTrueUsageWithinLimit(t *testing.T) {
	store := testdb.OpenTestDB(t)
	admin := usersdto.Actor{ID: "admin-1", Role: "admin"}

	// 场景 A：无消费上限（ChargeLimitMicrocredits=0），估算预占 1000，真实 Token 用量费用 5000（<= 10000 积分安全上限）可核定成功。
	orderNoCap := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u-tok-1", IdempotencyKey: "s3-tok-nocap", Capability: "text", BillingMode: billingdto.BillingModeToken,
		ReservedAmountMicrocredits: 1000, AmountMicrocredits: 1000, ChargeLimitSet: false, ChargeLimitMicrocredits: 0,
		InputTokenPriceMicrocredits: 1_000_000, OutputTokenPriceMicrocredits: 1_000_000, MultiplierBasisPoints: 10_000,
		RequestHash: "h-tok-1",
	}, 10_000)
	if err := MarkBillingUncertain(store, orderNoCap.ID, "待核对"); err != nil {
		t.Fatal(err)
	}
	// 超出单笔安全上限（10,000 积分）必须拒绝。
	if _, err := SettleUncertainBillingOrder(store, admin, orderNoCap.ID, AdminSettlementEvidenceRequest{
		ReviewVersion:      currentReviewVersion(t, store, orderNoCap.ID),
		AmountMicrocredits: billingrules.MaxManualTokenSettlementMicrocredits + 1,
		Note:               "超过安全上限",
	}, testTaskSnapshots()); err == nil {
		t.Fatal("token manual settle above MaxManualTokenSettlementMicrocredits must fail")
	}
	// 按真实 Token 用量（3000 input + 2000 output = 5000 microcredits > 1000 reserved）核定成功。
	if _, err := SettleUncertainBillingOrder(store, admin, orderNoCap.ID, AdminSettlementEvidenceRequest{
		ReviewVersion: currentReviewVersion(t, store, orderNoCap.ID),
		InputTokens:   3000, OutputTokens: 2000, Note: "按真实用量核定",
	}, testTaskSnapshots()); err != nil {
		t.Fatalf("token manual settle above reserved failed: %v", err)
	}
	storedNoCap, _ := billingrepository.NewStore(store).GetBillingOrder(orderNoCap.ID)
	if storedNoCap.Status != billingdto.BillingStatusSettled || storedNoCap.ActualAmountMicrocredits != 5000 {
		t.Fatalf("storedNoCap = %+v, want settled actual=5000", storedNoCap)
	}

	// 场景 B：存在正数 ChargeLimit=4000，估算预占 1000，核定 3500 成功；若试图核定 4500（超 ChargeLimit）必须拒绝。
	orderCapped := seedBillingOrder(t, store, billingdto.BillingOrder{
		UserID: "u-tok-2", IdempotencyKey: "s3-tok-cap", Capability: "text", BillingMode: billingdto.BillingModeToken,
		ReservedAmountMicrocredits: 1000, AmountMicrocredits: 1000, ChargeLimitSet: true, ChargeLimitMicrocredits: 4000,
		InputTokenPriceMicrocredits: 1_000_000, OutputTokenPriceMicrocredits: 1_000_000, MultiplierBasisPoints: 10_000,
		RequestHash: "h-tok-2",
	}, 10_000)
	if err := MarkBillingUncertain(store, orderCapped.ID, "待核对"); err != nil {
		t.Fatal(err)
	}
	if _, err := SettleUncertainBillingOrder(store, admin, orderCapped.ID, AdminSettlementEvidenceRequest{
		ReviewVersion: currentReviewVersion(t, store, orderCapped.ID), AmountMicrocredits: 4500, Note: "超上限",
	}, testTaskSnapshots()); err == nil {
		t.Fatal("token manual settle above ChargeLimit must fail")
	}
	if _, err := SettleUncertainBillingOrder(store, admin, orderCapped.ID, AdminSettlementEvidenceRequest{
		ReviewVersion: currentReviewVersion(t, store, orderCapped.ID), AmountMicrocredits: 3500, Note: "上限内真实用量",
	}, testTaskSnapshots()); err != nil {
		t.Fatalf("token manual settle within ChargeLimit failed: %v", err)
	}
}

// TestS3MaxCreditsEnforcedWithoutAgentTurnID 验证 RC-06：
// 无论 AgentTurnID 是否为空，只要 MaxCreditsMicrocredits > 0 均严格校验不突破且 orderChargeLimit <= MaxCreditsMicrocredits。
func TestS3MaxCreditsEnforcedWithoutAgentTurnID(t *testing.T) {
	store := testdb.OpenTestDB(t)
	source := &billingdto.ChannelPricing{
		ChannelID: "ch-tok", ModelKey: "gpt-tok", Capability: "text", BillingMode: billingdto.BillingModeToken,
		PriceCurrency: billingdto.PriceCurrencyCredits,
		Tiers: []billingdto.ChannelPriceTier{{
			ID: "tier-tok", Enabled: true, PriceConfigured: true, BillingMode: billingdto.BillingModeToken,
			InputTokenPriceMicrocredits: 1_000_000, OutputTokenPriceMicrocredits: 1_000_000,
		}},
	}
	svc := NewPricing(store, PricingDeps{
		Catalog: fakePricingCatalog{items: map[string]*billingdto.ChannelPricing{"ch-tok\x00gpt-tok": source}},
		Users:   defaultPricingUsers(),
	})
	seedPoolCredits(t, store, "u-max", billingdto.CreditPoolGeneral, 10_000_000)

	// 无 AgentTurnID 但 MaxCreditsMicrocredits 小于预占金额，必须返回 ReasonAgentBudgetExceeded。
	_, err := svc.ReserveBillingForModel(ReserveBillingRequest{
		UserID: "u-max", IdempotencyKey: "s3-max-reject", ModelKey: "gpt-tok", Capability: "text",
		ChannelID: "ch-tok", PriceTierID: "tier-tok", Quantity: 5000,
		MaxCreditsMicrocredits: 1000,
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAgentBudgetExceeded {
		t.Fatalf("expected ReasonAgentBudgetExceeded without AgentTurnID, got %v", err)
	}

	// 无 AgentTurnID 且 MaxCreditsMicrocredits=8000 >= 预占 5000，成功建单且 ChargeLimitMicrocredits == 8000 <= MaxCredits。
	order, err := svc.ReserveBillingForModel(ReserveBillingRequest{
		UserID: "u-max", IdempotencyKey: "s3-max-ok", ModelKey: "gpt-tok", Capability: "text",
		ChannelID: "ch-tok", PriceTierID: "tier-tok", Quantity: 5000,
		MaxCreditsMicrocredits: 8000,
	})
	if err != nil {
		t.Fatalf("reserve within MaxCredits failed: %v", err)
	}
	if !order.ChargeLimitSet || order.ChargeLimitMicrocredits != 8000 {
		t.Fatalf("order chargeLimit = (%v, %d), want (true, 8000)", order.ChargeLimitSet, order.ChargeLimitMicrocredits)
	}
}

// TestS3NegativeGeneralPoolDoesNotBlockDedicatedPool 验证 RC-06：
// 通用池负余额时，专用池（image/video）余额充足的预占、直接消费与线路切线补差均不被通用池连坐阻断。
func TestS3NegativeGeneralPoolDoesNotBlockDedicatedPool(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := billingrepository.NewStore(store)
	userID := "u-neg-gen"

	// 制造通用池负余额（-500），同时给图片专用池充值 2000。
	if _, err := repo.GetOrCreateCreditAccount(userID); err != nil {
		t.Fatal(err)
	}
	if err := store.Table("credit_accounts").Where("user_id = ?", userID).
		Updates(map[string]any{"available_microcredits": -500, "image_available_microcredits": 2000}).Error; err != nil {
		t.Fatal(err)
	}

	// 1. ReserveBillingOrder 仅用图片专用池（fromPreferred=600, fromGeneral=0）必须成功。
	order, err := repo.ReserveBillingOrder(&billingdto.BillingOrder{
		UserID: userID, IdempotencyKey: "s3-neg-reserve", RequestHash: "h-neg",
		Capability: "image", Pool: string(billingdto.CreditPoolImage),
		ReservedAmountMicrocredits: 600, AmountMicrocredits: 600,
		BillingAccountID: billingdto.PersonalAccountID(userID),
	})
	if err != nil {
		t.Fatalf("ReserveBillingOrder blocked by negative general pool: %v", err)
	}
	if order.FromPreferredMicro != 600 || order.FromGeneralMicro != 0 {
		t.Fatalf("unexpected pool split: pref=%d gen=%d", order.FromPreferredMicro, order.FromGeneralMicro)
	}

	// 2. AdjustBillingOrderReserveInTx 补差 400 全部由图片专用池承担（takeGeneral=0）必须成功。
	if err := store.Transaction(func(tx *gorm.DB) error {
		locked, lockErr := billingrepository.LockBillingOrder(tx, order.ID)
		if lockErr != nil {
			return lockErr
		}
		adj, adjErr := billingrepository.AdjustBillingOrderReserveInTx(tx, locked, 1000, "ch-2", "img-2", "切线补差")
		if adjErr != nil {
			return adjErr
		}
		if adj.FromPreferredMicro != 1000 || adj.FromGeneralMicro != 0 {
			t.Fatalf("unexpected adj split: %+v", adj)
		}
		return nil
	}); err != nil {
		t.Fatalf("AdjustBillingOrderReserveInTx blocked by negative general pool: %v", err)
	}

	// 3. ConsumePoolCreditsWithLedger 直接消费 500 全部由图片专用池承担（fromGeneral=0）必须成功。
	if _, err := repo.ConsumePoolCreditsWithLedger(userID, billingdto.CreditPoolImage, 500, billingdto.CreditLedgerEntry{
		Type: billingdto.CreditLedgerConsume, Note: "专用池消费",
	}); err != nil {
		t.Fatalf("ConsumePoolCreditsWithLedger blocked by negative general pool: %v", err)
	}
	acc := orderAccount(t, store, userID)
	if acc.AvailableMicrocredits != -500 || acc.ImageAvailableMicrocredits != 500 || acc.ImageReservedMicrocredits != 1000 {
		t.Fatalf("final account = %+v, want gen=-500 imgAvail=500 imgReserved=1000", acc)
	}
}
