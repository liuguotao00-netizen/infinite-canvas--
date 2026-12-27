package payment

import (
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	usersdto "mfncanvas/internal/modules/users/dto"
)

func seedFulfillTestUser(t *testing.T, db *gorm.DB, userID string) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersdto.User{
		ID:        userID,
		Username:  userID,
		Role:      usersdto.UserRoleUser,
		Status:    usersdto.UserStatusActive,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Table("users").Create(&user).Error; err != nil {
		t.Fatalf("create user %s: %v", userID, err)
	}
}

func makeFulfillCreditsOrder(id, userID, merchantNo string, status paymentdto.PaymentOrderStatus, now string) paymentmodel.PaymentOrder {
	return paymentmodel.PaymentOrder{
		ID:                  id,
		UserID:              userID,
		IdempotencyKey:      "idem-" + id,
		ProductID:           "prod-credits-1",
		ProductName:         "测试积分包",
		ProductKind:         paymentdto.ProductKindCredits,
		ProductSnapshotAt:   now,
		CreditsMicrocredits: 2_500_000,
		AmountFen:           1000,
		Currency:            "CNY",
		ChargeAmountFen:     1000,
		ChargeCurrency:      "CNY",
		Status:              status,
		ProviderID:          "alipay-page-pay",
		ProviderConfigID:    "cfg-alipay-1",
		StockReserved:       true,
		MerchantOrderNo:     merchantNo,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
}

func TestFulfillPaymentOrderCreditsIdempotentAndTradeNoConflict(t *testing.T) {
	db := testdb.OpenTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339)
	const userID = "u-gw-fulfill-idem"
	seedFulfillTestUser(t, db, userID)

	order := makeFulfillCreditsOrder("po-gw-1", userID, "mch-gw-1", paymentdto.PaymentOrderStatusPending, now)
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}

	// 空流水号与不存在订单必须拒绝履约。
	if err := FulfillPaymentOrder(db, order.MerchantOrderNo, "   ", "raw", now); err == nil || !strings.Contains(err.Error(), "缺少渠道流水号") {
		t.Fatalf("blank tradeNo err = %v, want missing trade no error", err)
	}
	if err := FulfillPaymentOrder(db, "mch-missing", "trade-x", "raw", now); err == nil || !strings.Contains(err.Error(), "订单不存在") {
		t.Fatalf("missing order err = %v, want not found error", err)
	}

	// 首次履约成功入账并释放库存预占标记。
	if err := FulfillPaymentOrder(db, order.MerchantOrderNo, "trade-gw-1", `{"ok":true}`, now); err != nil {
		t.Fatalf("first fulfill: %v", err)
	}
	var updated paymentmodel.PaymentOrder
	if err := db.Where("id = ?", order.ID).First(&updated).Error; err != nil {
		t.Fatal(err)
	}
	if updated.Status != paymentdto.PaymentOrderStatusCredited || updated.ProviderTradeNo != "trade-gw-1" || updated.StockReserved || updated.CreditedAt == "" {
		t.Fatalf("unexpected credited order: %+v", updated)
	}

	var available int64
	if err := db.Table("credit_accounts").Where("user_id = ?", userID).Select("available_microcredits").Scan(&available).Error; err != nil {
		t.Fatal(err)
	}
	if available != 2_500_000 {
		t.Fatalf("available_microcredits = %d, want 2500000", available)
	}
	var ledgerCount int64
	if err := db.Table("credit_ledger_entries").Where("payment_order_id = ?", order.ID).Count(&ledgerCount).Error; err != nil || ledgerCount != 1 {
		t.Fatalf("ledger count = %d err=%v, want 1", ledgerCount, err)
	}

	// 相同渠道流水号幂等重放：不重复加钱、不新增流水。
	if err := FulfillPaymentOrder(db, order.MerchantOrderNo, "trade-gw-1", `{"replay":true}`, now); err != nil {
		t.Fatalf("idempotent replay failed: %v", err)
	}
	if err := db.Table("credit_accounts").Where("user_id = ?", userID).Select("available_microcredits").Scan(&available).Error; err != nil || available != 2_500_000 {
		t.Fatalf("replay mutated credits: available=%d err=%v", available, err)
	}
	if err := db.Table("credit_ledger_entries").Where("payment_order_id = ?", order.ID).Count(&ledgerCount).Error; err != nil || ledgerCount != 1 {
		t.Fatalf("replay created duplicate ledger: count=%d err=%v", ledgerCount, err)
	}

	// 已入账订单收到不同渠道流水号必须报支付凭据冲突。
	if err := FulfillPaymentOrder(db, order.MerchantOrderNo, "trade-gw-other", "raw", now); err == nil || !strings.Contains(err.Error(), "支付凭据冲突") {
		t.Fatalf("conflicting replay tradeNo err = %v, want conflict", err)
	}

	// 另一笔待支付订单试图复用同一渠道流水号必须拒绝。
	second := makeFulfillCreditsOrder("po-gw-2", userID, "mch-gw-2", paymentdto.PaymentOrderStatusPending, now)
	if err := db.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	if err := FulfillPaymentOrder(db, second.MerchantOrderNo, "trade-gw-1", "raw", now); err == nil || !strings.Contains(err.Error(), "渠道流水号冲突") {
		t.Fatalf("shared tradeNo err = %v, want conflict", err)
	}
}

func TestFulfillPaymentOrderLockOrderUserAndCreditBeforeOrder(t *testing.T) {
	db := testdb.OpenTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339)
	const userID = "u-gw-lock-order"
	seedFulfillTestUser(t, db, userID)

	order := makeFulfillCreditsOrder("po-gw-lock", userID, "mch-gw-lock", paymentdto.PaymentOrderStatusPending, now)
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var lockedTables []string
	seen := map[string]bool{}
	const cbName = "test_gw_fulfill_lock_order"
	if err := db.Callback().Query().After("gorm:query").Register(cbName, func(tx *gorm.DB) {
		if tx.Statement == nil {
			return
		}
		if _, hasFor := tx.Statement.Clauses["FOR"]; !hasFor {
			return
		}
		switch tx.Statement.Table {
		case "users", "credit_accounts", "payment_orders":
			mu.Lock()
			if !seen[tx.Statement.Table] {
				seen[tx.Statement.Table] = true
				lockedTables = append(lockedTables, tx.Statement.Table)
			}
			mu.Unlock()
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Callback().Query().Remove(cbName) })

	if err := FulfillPaymentOrder(db, order.MerchantOrderNo, "trade-gw-lock", "notify", now); err != nil {
		t.Fatalf("fulfill: %v", err)
	}

	pos := func(table string) int {
		for i, name := range lockedTables {
			if name == table {
				return i
			}
		}
		return -1
	}
	usersIdx, creditIdx, orderIdx := pos("users"), pos("credit_accounts"), pos("payment_orders")
	if usersIdx < 0 || creditIdx < 0 || orderIdx < 0 || usersIdx > orderIdx || creditIdx > orderIdx {
		t.Fatalf("payment fulfill lock order must lock users and credit_accounts before payment_orders, got %v", lockedTables)
	}
}

func TestFulfillPaymentOrderClosedOrderPaidRecordsAnomalyWithoutAutoRefundOrGrant(t *testing.T) {
	db := testdb.OpenTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339)
	const userID = "u-gw-closed-paid"
	seedFulfillTestUser(t, db, userID)

	order := makeFulfillCreditsOrder("po-gw-closed", userID, "mch-gw-closed", paymentdto.PaymentOrderStatusClosed, now)
	order.ClosedAt = now
	order.StockReserved = false
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}

	// 已关闭订单收到真实支付通知：写 payment_anomalies 一等表，不发放权益、不改 credited、不自动退款。
	if err := FulfillPaymentOrder(db, order.MerchantOrderNo, "trade-closed-1", `{"status":"TRADE_SUCCESS"}`, now); err != nil {
		t.Fatalf("fulfill closed order: %v", err)
	}
	// 重复通知同一已关闭订单必须幂等，不产生重复异常行。
	if err := FulfillPaymentOrder(db, order.MerchantOrderNo, "trade-closed-1", `{"status":"TRADE_SUCCESS"}`, now); err != nil {
		t.Fatalf("replay fulfill closed order: %v", err)
	}

	var stored paymentmodel.PaymentOrder
	if err := db.Where("id = ?", order.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != paymentdto.PaymentOrderStatusClosed {
		t.Fatalf("closed order status must remain closed, got %q", stored.Status)
	}
	if stored.ProviderTradeNo != "trade-closed-1" || !strings.Contains(stored.LastError, "trade-closed-1") {
		t.Fatalf("closed order audit fields missing: tradeNo=%q lastError=%q", stored.ProviderTradeNo, stored.LastError)
	}

	var anomalies []paymentmodel.PaymentAnomaly
	if err := db.Where("order_id = ?", order.MerchantOrderNo).Find(&anomalies).Error; err != nil {
		t.Fatal(err)
	}
	if len(anomalies) != 1 {
		t.Fatalf("payment_anomalies count = %d, want 1", len(anomalies))
	}
	anomaly := anomalies[0]
	if anomaly.Kind != paymentdto.PaymentAnomalyKindClosedOrderPaid ||
		anomaly.Status != paymentdto.PaymentAnomalyStatusOpen ||
		anomaly.ProviderTradeNo != "trade-closed-1" ||
		anomaly.AmountFen != order.ChargeAmountFen ||
		anomaly.Currency != order.ChargeCurrency ||
		anomaly.ProviderID != order.ProviderID ||
		anomaly.ConfigID != order.ProviderConfigID {
		t.Fatalf("unexpected anomaly row: %+v", anomaly)
	}

	// 不得向用户发放任何算力或产生流水（也不触发自动退款）。
	var ledgerCount int64
	if err := db.Table("credit_ledger_entries").Where("user_id = ?", userID).Count(&ledgerCount).Error; err != nil || ledgerCount != 0 {
		t.Fatalf("closed order must not grant credits: ledgerCount=%d err=%v", ledgerCount, err)
	}
	var accountCount int64
	if err := db.Table("credit_accounts").Where("user_id = ? AND available_microcredits > 0", userID).Count(&accountCount).Error; err != nil || accountCount != 0 {
		t.Fatalf("closed order must not credit account: accountCount=%d err=%v", accountCount, err)
	}
}

func TestFulfillPaymentOrderRejectsInvalidSnapshot(t *testing.T) {
	db := testdb.OpenTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339)
	const userID = "u-gw-invalid-snap"
	seedFulfillTestUser(t, db, userID)

	badOrder := makeFulfillCreditsOrder("po-gw-bad", userID, "mch-gw-bad", paymentdto.PaymentOrderStatusPending, now)
	badOrder.ProductSnapshotAt = ""
	if err := db.Create(&badOrder).Error; err != nil {
		t.Fatal(err)
	}
	if err := FulfillPaymentOrder(db, badOrder.MerchantOrderNo, "trade-bad-1", "raw", now); err == nil {
		t.Fatal("expected error for missing product snapshot")
	}

	var stored paymentmodel.PaymentOrder
	if err := db.Where("id = ?", badOrder.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != paymentdto.PaymentOrderStatusPending {
		t.Fatalf("failed fulfill must leave order pending, got %q", stored.Status)
	}
}

func seedFulfillUserGroup(t *testing.T, db *gorm.DB, code string) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339)
	if err := db.Table("user_groups").Create(&usersdto.UserGroup{
		ID:               "ug-" + code,
		Code:             code,
		Name:             "测试组-" + code,
		RatioBasisPoints: 10000,
		AllChannels:      true,
		CreatedAt:        now,
		UpdatedAt:        now,
	}).Error; err != nil {
		t.Fatalf("create user group %s: %v", code, err)
	}
}

func makeFulfillMembershipOrder(id, userID, merchantNo, groupCode, snapshotAt, now string) paymentmodel.PaymentOrder {
	return paymentmodel.PaymentOrder{
		ID:                  id,
		UserID:              userID,
		IdempotencyKey:      "idem-" + id,
		ProductID:           "membership-month",
		ProductName:         "原月卡文案",
		ProductKind:         paymentdto.ProductKindMembership,
		ProductSnapshotAt:   snapshotAt,
		MembershipDays:      30,
		MembershipGroup:     groupCode,
		CreditsMicrocredits: 1_500_000,
		AmountFen:           1990,
		Currency:            "CNY",
		ChargeAmountFen:     1990,
		ChargeCurrency:      "CNY",
		Status:              paymentdto.PaymentOrderStatusPending,
		ProviderID:          "alipay-page-pay",
		ProviderConfigID:    "cfg-alipay-1",
		StockReserved:       true,
		MerchantOrderNo:     merchantNo,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
}

// HIGH-02（A4-A）：管理员修改会员商品名/文案/价格并刷新 updated_at 后，
// 已付款会员订单仍严格按 payment_orders 冻结快照正常履约到账，不因商品版本更新阻断入账。
func TestFulfillPaidMembershipOrderIgnoresProductUpdateAndUsesFrozenSnapshot(t *testing.T) {
	db := testdb.OpenTestDB(t)
	base := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	now := base.Format(time.RFC3339)
	const userID = "u-gw-member-frozen"
	seedFulfillTestUser(t, db, userID)
	seedFulfillUserGroup(t, db, "vip")

	oldSnapshot := "2026-12-01T00:00:00Z"
	newUpdatedAt := "2026-12-24T12:00:00Z"
	// 商品已被管理员改名、改价、改赠分并更新 updated_at。
	if err := db.Table("topup_products").Omit("SaleStatus", "CanPurchase").Create(&billingdto.TopupProduct{
		ID:                  "membership-month",
		Name:                "改版后的月卡文案",
		Kind:                billingdto.TopupProductKindMembership,
		Enabled:             true,
		Currency:            "CNY",
		AmountFen:           2990,
		MembershipDays:      15,
		MembershipGroup:     "vip",
		CreditsMicrocredits: 500_000,
		SaleStrategy:        billingdto.TopupSaleStrategyUnlimited,
		UpdatedAt:           newUpdatedAt,
	}).Error; err != nil {
		t.Fatal(err)
	}

	order := makeFulfillMembershipOrder("po-gw-mem-ok", userID, "mch-gw-mem-ok", "vip", oldSnapshot, now)
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}

	if err := FulfillPaymentOrder(db, order.MerchantOrderNo, "trade-mem-ok-1", `{"ok":true}`, now); err != nil {
		t.Fatalf("paid membership order must fulfill from frozen snapshot after product edit: %v", err)
	}

	var stored paymentmodel.PaymentOrder
	if err := db.Where("id = ?", order.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	wantEnd := base.Add(30 * 24 * time.Hour).Format(time.RFC3339)
	if stored.Status != paymentdto.PaymentOrderStatusCredited || stored.MembershipGroup != "vip" || stored.MembershipEndsAt != wantEnd {
		t.Fatalf("stored order = %+v, want credited + frozen 30d window %s", stored, wantEnd)
	}
	var available int64
	if err := db.Table("credit_accounts").Where("user_id = ?", userID).Select("available_microcredits").Scan(&available).Error; err != nil {
		t.Fatal(err)
	}
	if available != 1_500_000 {
		t.Fatalf("available_microcredits = %d, want frozen snapshot 1500000", available)
	}
}

// HIGH-02（A4-A）：已付款会员订单的目标用户组已被删除时，不发放权益、不标 credited，
// 原子幂等写入 payment_anomalies (kind=membership_group_missing) 交财务人工处理而不丢单。
func TestFulfillPaidMembershipOrderMissingUserGroupRecordsAnomalyWithoutLoss(t *testing.T) {
	db := testdb.OpenTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339)
	const userID = "u-gw-member-missing-group"
	seedFulfillTestUser(t, db, userID)

	order := makeFulfillMembershipOrder("po-gw-mem-missing", userID, "mch-gw-mem-missing", "deleted-vip", "2026-12-01T00:00:00Z", now)
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}

	// 两次通知幂等写入单条 payment_anomalies，且必须显式返回 Credited=false + AnomalyReason=membership_group_missing。
	for i := range 2 {
		res, err := FulfillPaymentOrderResult(db, order.MerchantOrderNo, "trade-mem-missing-1", `{"ok":true}`, now)
		if err != nil {
			t.Fatalf("fulfill #%d with missing user group must commit anomaly without error: %v", i+1, err)
		}
		if res.Credited || res.AnomalyReason != paymentdto.PaymentAnomalyKindMembershipGroupMissing {
			t.Fatalf("fulfill #%d result = %+v, want Credited=false AnomalyReason=%s", i+1, res, paymentdto.PaymentAnomalyKindMembershipGroupMissing)
		}
	}
	// 不同流水号必须报支付凭据冲突，不得覆盖。
	if err := FulfillPaymentOrder(db, order.MerchantOrderNo, "trade-mem-missing-other", `{"ok":true}`, now); err == nil || !strings.Contains(err.Error(), "支付凭据冲突") {
		t.Fatalf("conflicting tradeNo err = %v, want conflict", err)
	}

	var stored paymentmodel.PaymentOrder
	if err := db.Where("id = ?", order.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != paymentdto.PaymentOrderStatusPaidAnomaly || stored.StockReserved || stored.ProviderTradeNo != "trade-mem-missing-1" || stored.PaidAt != now || !strings.Contains(stored.LastError, "deleted-vip") {
		t.Fatalf("order tracking fields unexpected: %+v", stored)
	}

	var anomalies []paymentmodel.PaymentAnomaly
	if err := db.Where("order_id = ? AND kind = ?", order.MerchantOrderNo, paymentdto.PaymentAnomalyKindMembershipGroupMissing).Find(&anomalies).Error; err != nil {
		t.Fatal(err)
	}
	if len(anomalies) != 1 {
		t.Fatalf("anomalies count = %d, want 1", len(anomalies))
	}
	a := anomalies[0]
	if a.Status != paymentdto.PaymentAnomalyStatusOpen || a.ProviderTradeNo != "trade-mem-missing-1" || a.AmountFen != order.ChargeAmountFen || a.Currency != order.ChargeCurrency {
		t.Fatalf("unexpected anomaly: %+v", a)
	}

	// 不得发放积分或写入会员到期时间。
	var ledgerCount int64
	if err := db.Table("credit_ledger_entries").Where("user_id = ?", userID).Count(&ledgerCount).Error; err != nil || ledgerCount != 0 {
		t.Fatalf("missing group must not grant bonus credits: ledgerCount=%d err=%v", ledgerCount, err)
	}
	var membershipUntil string
	if err := db.Table("users").Where("id = ?", userID).Select("membership_until").Scan(&membershipUntil).Error; err != nil || membershipUntil != "" {
		t.Fatalf("missing group must not extend membership_until=%q err=%v", membershipUntil, err)
	}
}
