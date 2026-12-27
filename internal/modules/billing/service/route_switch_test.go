package service

import (
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	kernel "mfncanvas/internal/platform/kernel"
	pricevalue "mfncanvas/internal/shared/pricing"
)

func channelSwitchFixture(t *testing.T) (*gorm.DB, Pricing, map[string]*billingdto.ChannelPricing, map[string]*pricevalue.LogicalModelPricing, *fakeUserPricing) {
	t.Helper()
	store := testdb.OpenTestDB(t)
	channels := map[string]*billingdto.ChannelPricing{
		"chA\x00mA": unifiedPricingFixture("chA", "mA", "tierA", 8_000_000, 5_000_000, billingdto.BillingModeFixedRequest),
		"chB\x00mB": unifiedPricingFixture("chB", "mB", "tierB", 12_000_000, 7_000_000, billingdto.BillingModeFixedRequest),
	}
	logical := map[string]*pricevalue.LogicalModelPricing{"lm1": unifiedLogicalModel("lm1", billingdto.BillingModeFixedRequest, 10_000_000)}
	users := defaultPricingUsers()
	svc := unifiedPricingService(store, channels, logical, users)
	if _, err := billingrepository.NewStore(store).AddPoolAvailable("u1", billingdto.CreditPoolGeneral, 100_000_000); err != nil {
		t.Fatal(err)
	}
	return store, svc, channels, logical, &users
}

func reserveFixedOrder(t *testing.T, svc Pricing, req ReserveBillingRequest) *billingdto.BillingOrder {
	t.Helper()
	order, err := svc.ReserveBillingForModel(req)
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	return order
}

func TestChannelRouteSwitchOverChargeLimitRejectedWithoutMutation(t *testing.T) {
	store, svc, _, _, _ := channelSwitchFixture(t)
	order := reserveFixedOrder(t, svc, ReserveBillingRequest{
		UserID: "u1", IdempotencyKey: "ch-up", ModelKey: "mA", Capability: "text",
		ChannelID: "chA", PriceTierID: "tierA", Quantity: 1, TaskID: "task-up",
	})
	req := RouteSwitchRequest{
		OrderID: order.ID, TaskID: "task-up", UserID: "u1", Capability: "text",
		PricePolicy: "channel", ChannelID: "chB", ModelKey: "mB", PriceTierID: "tierB", Quantity: 1,
	}
	err := store.Transaction(func(tx *gorm.DB) error {
		_, switchErr := svc.ApplyRouteSwitchInTx(tx, req)
		return switchErr
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonConflict {
		t.Fatalf("over-cap switch must return 409 conflict, got %v", err)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.ChannelID != "chA" || stored.ModelKey != "mA" || stored.AmountMicrocredits != 8_000_000 ||
		stored.ReservedAmountMicrocredits != 8_000_000 || stored.ChargeLimitMicrocredits != 8_000_000 ||
		stored.CostPricing.UnitPriceMicrocredits != 5_000_000 {
		t.Fatalf("order mutated after over-cap rejection: %#v", stored)
	}
	account, _ := billingrepository.NewStore(store).GetOrCreateCreditAccount("u1")
	if account.AvailableMicrocredits != 92_000_000 || account.ReservedMicrocredits != 8_000_000 {
		t.Fatalf("account mutated after rejection: %#v", account)
	}
	var ledgerCount int64
	if err := store.Model(&billingmodel.CreditLedgerEntry{}).Where("billing_order_id = ?", order.ID).Count(&ledgerCount).Error; err != nil || ledgerCount != 1 {
		t.Fatalf("unexpected ledger entries=%d err=%v", ledgerCount, err)
	}
}

func TestChannelRouteSwitchReleaseHoldAndReReserveWithinOriginalLimit(t *testing.T) {
	store, svc, _, _, _ := channelSwitchFixture(t)
	order := reserveFixedOrder(t, svc, ReserveBillingRequest{
		UserID: "u1", IdempotencyKey: "ch-down", ModelKey: "mB", Capability: "text",
		ChannelID: "chB", PriceTierID: "tierB", Quantity: 1, TaskID: "task-down",
	})
	req := RouteSwitchRequest{
		OrderID: order.ID, TaskID: "task-down", UserID: "u1", Capability: "text",
		PricePolicy: "channel", ChannelID: "chA", ModelKey: "mA", PriceTierID: "tierA", Quantity: 1,
	}
	var result *RouteSwitchResult
	if err := store.Transaction(func(tx *gorm.DB) error {
		var switchErr error
		result, switchErr = svc.ApplyRouteSwitchInTx(tx, req)
		return switchErr
	}); err != nil {
		t.Fatalf("switch down: %v", err)
	}
	if result.AmountMicrocredits != 8_000_000 || result.ReservedMicrocredits != 8_000_000 {
		t.Fatalf("switch result = %#v", result)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.ChannelID != "chA" || stored.ModelKey != "mA" || stored.TierID != "tierA" || stored.AmountMicrocredits != 8_000_000 ||
		stored.ReservedAmountMicrocredits != 8_000_000 || stored.UnitPriceMicrocredits != 8_000_000 || stored.CostPricing.UnitPriceMicrocredits != 5_000_000 ||
		stored.FromGeneralMicro != 8_000_000 || stored.ChargeLimitMicrocredits != 12_000_000 || stored.AuthorizedHoldLimitMicrocredits != 12_000_000 {
		t.Fatalf("switched order = %#v", stored)
	}
	account, _ := billingrepository.NewStore(store).GetOrCreateCreditAccount("u1")
	if account.AvailableMicrocredits != 92_000_000 || account.ReservedMicrocredits != 8_000_000 {
		t.Fatalf("account after release = %#v", account)
	}
	var refunds int64
	if err := store.Model(&billingmodel.CreditLedgerEntry{}).
		Where("billing_order_id = ? AND type = ? AND amount_microcredits = ?", order.ID, billingdto.CreditLedgerRefund, 4_000_000).
		Count(&refunds).Error; err != nil || refunds != 1 {
		t.Fatalf("refund ledger count=%d err=%v", refunds, err)
	}

	// 再切回 12：在原授权上限 12 内原子补扣差额 4。
	back := RouteSwitchRequest{
		OrderID: order.ID, TaskID: "task-down", UserID: "u1", Capability: "text",
		PricePolicy: "channel", ChannelID: "chB", ModelKey: "mB", PriceTierID: "tierB", Quantity: 1,
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		_, switchErr := svc.ApplyRouteSwitchInTx(tx, back)
		return switchErr
	}); err != nil {
		t.Fatalf("switch back: %v", err)
	}
	account, _ = billingrepository.NewStore(store).GetOrCreateCreditAccount("u1")
	if account.AvailableMicrocredits != 88_000_000 || account.ReservedMicrocredits != 12_000_000 {
		t.Fatalf("account after switch back = %#v", account)
	}
	var reserves int64
	if err := store.Model(&billingmodel.CreditLedgerEntry{}).
		Where("billing_order_id = ? AND type = ? AND reserved_delta_microcredits = ?", order.ID, billingdto.CreditLedgerReserve, 4_000_000).
		Count(&reserves).Error; err != nil || reserves != 1 {
		t.Fatalf("switch back reserve ledger count=%d err=%v", reserves, err)
	}
}

func TestChannelRouteSwitchInsufficientBalanceRollsBackCleanly(t *testing.T) {
	store, svc, _, _, _ := channelSwitchFixture(t)
	order := reserveFixedOrder(t, svc, ReserveBillingRequest{
		UserID: "u1", IdempotencyKey: "ch-low-bal", ModelKey: "mB", Capability: "text",
		ChannelID: "chB", PriceTierID: "tierB", Quantity: 1, TaskID: "task-low-bal",
	})
	// 先切到 chA(8) 释放 4，保留原上限 12。
	if err := store.Transaction(func(tx *gorm.DB) error {
		_, err := svc.ApplyRouteSwitchInTx(tx, RouteSwitchRequest{
			OrderID: order.ID, TaskID: "task-low-bal", UserID: "u1", Capability: "text",
			PricePolicy: "channel", ChannelID: "chA", ModelKey: "mA", PriceTierID: "tierA", Quantity: 1,
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// 将可用余额降到 1（不足以补差额 4），切回 chB(12) 必须失败并保持原状态不变。
	if err := store.Model(&billingmodel.CreditAccount{}).Where("user_id = ?", "u1").Update("available_microcredits", int64(1_000_000)).Error; err != nil {
		t.Fatal(err)
	}
	err := store.Transaction(func(tx *gorm.DB) error {
		_, switchErr := svc.ApplyRouteSwitchInTx(tx, RouteSwitchRequest{
			OrderID: order.ID, TaskID: "task-low-bal", UserID: "u1", Capability: "text",
			PricePolicy: "channel", ChannelID: "chB", ModelKey: "mB", PriceTierID: "tierB", Quantity: 1,
		})
		return switchErr
	})
	if err == nil {
		t.Fatal("insufficient balance switch must fail")
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.ChannelID != "chA" || stored.ReservedAmountMicrocredits != 8_000_000 {
		t.Fatalf("failed switch mutated order: %#v", stored)
	}
}

func TestChannelRouteSwitchUsesOriginalOrderCreatedAtForTokenPriceRules(t *testing.T) {
	store := testdb.OpenTestDB(t)
	// 下单时刻为 02:00（夜间折扣段 00:00-06:00），切线时刻已到 14:00（日间高价段）：
	// 备线必须沿用原订单创建时间 02:00 匹配夜间分时 Token 价格规则，写入正确 token_price_rules_json 且不超过上限。
	orderTime := time.Date(2026, 5, 1, 2, 0, 0, 0, pricevalue.TokenPricingLocation)
	switchTime := time.Date(2026, 5, 1, 14, 0, 0, 0, pricevalue.TokenPricingLocation)
	now := orderTime
	allDays := []int{1, 2, 3, 4, 5, 6, 7}
	dayNightRules := []pricevalue.TokenPriceRule{
		{
			Enabled: true, Weekdays: allDays, Start: "00:00", End: "06:00",
			InputTokenPriceMicrocredits: 1_000_000, OutputTokenPriceMicrocredits: 2_000_000,
		},
		{
			Enabled: true, Weekdays: allDays, Start: "06:00", End: "24:00",
			InputTokenPriceMicrocredits: 9_000_000, OutputTokenPriceMicrocredits: 18_000_000,
		},
	}
	makeTokenPricing := func(chID, modelKey, tierID string) *billingdto.ChannelPricing {
		return &billingdto.ChannelPricing{
			ChannelID: chID, ModelKey: modelKey, Capability: "text", BillingMode: billingdto.BillingModeToken,
			PriceCurrency: billingdto.PriceCurrencyCredits, PriceVersion: 1,
			Tiers: []billingdto.ChannelPriceTier{{
				ID: tierID, BillingMode: billingdto.BillingModeToken, PriceConfigured: true, Enabled: true,
				InputTokenPriceMicrocredits: 5_000_000, OutputTokenPriceMicrocredits: 10_000_000,
				TokenPriceRulesEnabled: true, TokenPriceRules: dayNightRules,
				CostPricing: pricevalue.CreditCostPricing{
					Configured: true, InputTokenPriceMicrocredits: 500_000, OutputTokenPriceMicrocredits: 1_000_000,
				},
			}},
		}
	}
	channels := map[string]*billingdto.ChannelPricing{
		"chA\x00tokA": makeTokenPricing("chA", "tokA", "tierTokA"),
		"chB\x00tokB": makeTokenPricing("chB", "tokB", "tierTokB"),
	}
	svc := NewPricing(store, PricingDeps{
		Catalog: fakePricingCatalog{items: channels},
		Users:   defaultPricingUsers(),
		Now:     func() time.Time { return now },
	})
	if _, err := billingrepository.NewStore(store).AddPoolAvailable("u1", billingdto.CreditPoolGeneral, 100_000_000); err != nil {
		t.Fatal(err)
	}
	order := reserveFixedOrder(t, svc, ReserveBillingRequest{
		UserID: "u1", IdempotencyKey: "tok-time-rule", ModelKey: "tokA", Capability: "text",
		ChannelID: "chA", PriceTierID: "tierTokA", Quantity: 1000,
		Context: map[string]string{"estimatedInputTokens": "1000"}, TaskID: "task-tok-time",
	})
	// 将订单创建时间明确固化为 02:00 UTC，随后推进当前时钟到 14:00 UTC。
	if err := store.Model(&billingmodel.BillingOrder{}).Where("id = ?", order.ID).Update("created_at", orderTime.Format(time.RFC3339)).Error; err != nil {
		t.Fatal(err)
	}
	now = switchTime

	if err := store.Transaction(func(tx *gorm.DB) error {
		_, err := svc.ApplyRouteSwitchInTx(tx, RouteSwitchRequest{
			OrderID: order.ID, TaskID: "task-tok-time", UserID: "u1", Capability: "text",
			PricePolicy: "channel", ChannelID: "chB", ModelKey: "tokB", PriceTierID: "tierTokB",
			Quantity: 1000, Context: map[string]string{"estimatedInputTokens": "1000"},
		})
		return err
	}); err != nil {
		t.Fatalf("token route switch using order created_at failed: %v", err)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.ChannelID != "chB" || stored.AmountMicrocredits != order.AmountMicrocredits {
		t.Fatalf("expected switched order to preserve night-slot quote amount=%d, got %+v", order.AmountMicrocredits, stored)
	}
	if !strings.Contains(stored.TokenPriceRulesJSON, `"input":1000000`) || strings.Contains(stored.TokenPriceRulesJSON, `"input":9000000`) {
		t.Fatalf("expected night-slot TokenPriceRulesJSON, got %s", stored.TokenPriceRulesJSON)
	}
}

func TestSwitchUnifiedRouteLocksUserPriceAndUpdatesCost(t *testing.T) {
	store, svc, _, logical, _ := channelSwitchFixture(t)
	order := reserveFixedOrder(t, svc, ReserveBillingRequest{
		UserID: "u1", IdempotencyKey: "unified-switch", ModelKey: "mA", Capability: "text",
		ChannelID: "chA", PriceTierID: "tierA", LogicalModelID: "lm1", PricePolicy: "unified", Quantity: 1, TaskID: "task-unified",
	})
	if order.PricePolicy != "unified" || order.TierID != "lm1" || order.CostPricing.UnitPriceMicrocredits != 5_000_000 {
		t.Fatalf("initial unified order = %#v", order)
	}
	// 即使后续逻辑模型价格或版本调整，unified 自动切线仍锁定原订单用户售价与版本，只更新供应商成本快照。
	logical["lm1"].RevisionVersion = 3
	logical["lm1"].UnitPriceMicrocredits = 15_000_000
	req := RouteSwitchRequest{
		OrderID: order.ID, TaskID: "task-unified", UserID: "u1", Capability: "text",
		LogicalModelID: "lm1", PricePolicy: "unified", ChannelID: "chB", ModelKey: "mB", PriceTierID: "tierB", Quantity: 1,
	}
	var result *RouteSwitchResult
	if err := store.Transaction(func(tx *gorm.DB) error {
		var switchErr error
		result, switchErr = svc.ApplyRouteSwitchInTx(tx, req)
		return switchErr
	}); err != nil {
		t.Fatalf("unified switch: %v", err)
	}
	if result.AmountMicrocredits != 10_000_000 || result.PriceVersion != 2 {
		t.Fatalf("unified switch result = %#v", result)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.ChannelID != "chB" || stored.ModelKey != "mB" || stored.PricePolicy != "unified" || stored.TierID != "lm1" ||
		stored.PriceVersion != 2 || stored.AmountMicrocredits != 10_000_000 || stored.UnitPriceMicrocredits != 10_000_000 ||
		stored.ReservedAmountMicrocredits != 10_000_000 || stored.ChargeLimitMicrocredits != 10_000_000 ||
		stored.CostPricing.UnitPriceMicrocredits != 7_000_000 {
		t.Fatalf("switched unified order = %#v", stored)
	}
	account, _ := billingrepository.NewStore(store).GetOrCreateCreditAccount("u1")
	if account.AvailableMicrocredits != 90_000_000 || account.ReservedMicrocredits != 10_000_000 {
		t.Fatalf("unified switch changed reservation: %#v", account)
	}
	var ledgerCount int64
	if err := store.Model(&billingmodel.CreditLedgerEntry{}).Where("billing_order_id = ?", order.ID).Count(&ledgerCount).Error; err != nil || ledgerCount != 1 {
		t.Fatalf("unified switch ledger entries=%d err=%v", ledgerCount, err)
	}
}

func TestSwitchUnifiedRouteCostMissingAndPolicyMismatchFailCleanly(t *testing.T) {
	store, svc, channels, _, _ := channelSwitchFixture(t)
	order := reserveFixedOrder(t, svc, ReserveBillingRequest{
		UserID: "u1", IdempotencyKey: "unified-cost-missing", ModelKey: "mA", Capability: "text",
		ChannelID: "chA", PriceTierID: "tierA", LogicalModelID: "lm1", PricePolicy: "unified", Quantity: 1, TaskID: "task-cost-missing",
	})
	channels["chB\x00mB"].Tiers[0].CostPricing.Configured = false
	_, err := svc.ApplyRouteSwitchInTx(store, RouteSwitchRequest{
		OrderID: order.ID, TaskID: "task-cost-missing", UserID: "u1", Capability: "text",
		LogicalModelID: "lm1", PricePolicy: "unified", ChannelID: "chB", ModelKey: "mB", PriceTierID: "tierB", Quantity: 1,
	})
	if !errors.Is(err, ErrModelPriceNotConfigured) {
		t.Fatalf("expected cost missing error, got %v", err)
	}
	// 跨策略切线（unified 订单尝试切 channel）必须拒绝。
	channels["chB\x00mB"].Tiers[0].CostPricing.Configured = true
	_, err = svc.ApplyRouteSwitchInTx(store, RouteSwitchRequest{
		OrderID: order.ID, TaskID: "task-cost-missing", UserID: "u1", Capability: "text",
		LogicalModelID: "lm1", PricePolicy: "channel", ChannelID: "chB", ModelKey: "mB", PriceTierID: "tierB", Quantity: 1,
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonConflict {
		t.Fatalf("expected policy mismatch conflict, got %v", err)
	}
	stored, _ := billingrepository.NewStore(store).GetBillingOrder(order.ID)
	if stored.ChannelID != "chA" || stored.AmountMicrocredits != 10_000_000 || stored.ReservedAmountMicrocredits != 10_000_000 {
		t.Fatalf("rejected switch mutated order: %#v", stored)
	}
}
