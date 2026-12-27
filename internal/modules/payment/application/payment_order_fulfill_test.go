package application

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/admin/repository"
	billingdto "mfncanvas/internal/modules/billing/dto"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersrepository "mfncanvas/internal/modules/users/repository"
	"mfncanvas/internal/platform/config"
)

func openPaymentTestStore(t *testing.T) *gorm.DB {
	t.Helper()
	store := testdb.OpenTestDB(t)
	if err := usersrepository.EnsureDefaultUserGroup(store); err != nil {
		t.Fatal(err)
	}
	if err := repository.SeedBundledPluginPlatformStates(store); err != nil {
		t.Fatal(err)
	}
	return store
}

func seedTopupProduct(t *testing.T, db *gorm.DB, product billingdto.TopupProduct) {
	t.Helper()
	if err := db.Table("topup_products").Omit("SaleStatus", "CanPurchase").Create(&product).Error; err != nil {
		t.Fatal(err)
	}
}

func TestFulfillPaymentOrderIdempotentByReferenceKey(t *testing.T) {
	store := openPaymentTestStore(t)

	previousCfg := config.Cfg
	t.Cleanup(func() { config.Cfg = previousCfg })
	config.Cfg = config.Config{StorageDriver: "postgres", DatabaseDSN: "postgres://postgres@localhost/test"}
	db := store
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersdto.User{ID: "u-pay", Username: "pay-user", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	merchant := "merchant-fulfill-once"
	order := paymentmodel.PaymentOrder{
		ID: "po-fulfill", UserID: user.ID, MerchantOrderNo: merchant, ProviderID: "alipay-page-pay",
		Status: paymentdto.PaymentOrderStatusPending, ProductKind: paymentdto.ProductKindCredits,
		ProductID: "prod-1", ProductName: "测试算力包", ProductSnapshotAt: now,
		Currency: "CNY", AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY",
		CreditsMicrocredits: 2_000_000, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	paidAt := now
	if err := payment.FulfillPaymentOrder(store, merchant, "trade-001", "notify:1", paidAt); err != nil {
		t.Fatal(err)
	}
	if err := payment.FulfillPaymentOrder(store, merchant, "trade-001", "notify:2", paidAt); err != nil {
		t.Fatal(err)
	}
	var credited paymentmodel.PaymentOrder
	if err := db.Where("id = ?", order.ID).First(&credited).Error; err != nil {
		t.Fatal(err)
	}
	if credited.Status != paymentdto.PaymentOrderStatusCredited {
		t.Fatalf("expected credited, got %s", credited.Status)
	}
	var ledgerCount int64
	if err := db.Model(&billingdto.CreditLedgerEntry{}).Where("payment_order_id = ?", order.ID).Count(&ledgerCount).Error; err != nil {
		t.Fatal(err)
	}
	if ledgerCount != 1 {
		t.Fatalf("expected 1 topup ledger row, got %d", ledgerCount)
	}
	ref := "payment:alipay-page-pay:" + merchant
	var refCount int64
	if err := db.Model(&billingdto.CreditLedgerEntry{}).Where("reference_key = ?", ref).Count(&refCount).Error; err != nil {
		t.Fatal(err)
	}
	if refCount != 1 {
		t.Fatalf("expected single reference_key grant, got %d", refCount)
	}
}
