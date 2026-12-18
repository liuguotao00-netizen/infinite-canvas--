package service

import (
	"testing"
	"time"

	"mfncanvas/internal/config"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func TestFulfillPaymentOrderIdempotentByReferenceKey(t *testing.T) {
	config.Cfg = config.Config{StorageDriver: "sqlite", DatabaseDSN: ":memory:"}
	db, err := repository.DB()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	user := model.User{ID: "u-pay", Username: "pay-user", Role: model.UserRoleUser, Status: model.UserStatusActive, CreatedAt: now}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	merchant := "merchant-fulfill-once"
	order := model.PaymentOrder{
		ID: "po-fulfill", UserID: user.ID, MerchantOrderNo: merchant, ProviderID: "alipay-page-pay",
		Status: model.PaymentOrderStatusPending, ProductKind: model.ProductKindCredits,
		ProductID: "prod-1", ProductName: "测试算力包",
		Currency: "CNY", AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY",
		CreditsMicrocredits: 2_000_000, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	paidAt := now
	if err := FulfillPaymentOrder(merchant, "trade-001", "notify:1", paidAt); err != nil {
		t.Fatal(err)
	}
	if err := FulfillPaymentOrder(merchant, "trade-001", "notify:2", paidAt); err != nil {
		t.Fatal(err)
	}
	var credited model.PaymentOrder
	if err := db.Where("id = ?", order.ID).First(&credited).Error; err != nil {
		t.Fatal(err)
	}
	if credited.Status != model.PaymentOrderStatusCredited {
		t.Fatalf("expected credited, got %s", credited.Status)
	}
	var ledgerCount int64
	if err := db.Model(&model.CreditLedgerEntry{}).Where("payment_order_id = ?", order.ID).Count(&ledgerCount).Error; err != nil {
		t.Fatal(err)
	}
	if ledgerCount != 1 {
		t.Fatalf("expected 1 topup ledger row, got %d", ledgerCount)
	}
	ref := "payment:alipay-page-pay:" + merchant
	var refCount int64
	if err := db.Model(&model.CreditLedgerEntry{}).Where("reference_key = ?", ref).Count(&refCount).Error; err != nil {
		t.Fatal(err)
	}
	if refCount != 1 {
		t.Fatalf("expected single reference_key grant, got %d", refCount)
	}
}
