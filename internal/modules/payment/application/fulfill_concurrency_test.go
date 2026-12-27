package application

import (
	"sync"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	usersdto "mfncanvas/internal/modules/users/dto"
)

func TestFulfillRejectsSharedProviderTradeNo(t *testing.T) {
	store := openPaymentTestStore(t)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersdto.User{ID: "u-trade", Username: "trade-user", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	makeOrder := func(id, merchant string) paymentmodel.PaymentOrder {
		return paymentmodel.PaymentOrder{
			ID: id, UserID: user.ID, MerchantOrderNo: merchant, ProviderID: "alipay-page-pay",
			Status: paymentdto.PaymentOrderStatusPending, ProductKind: paymentdto.ProductKindCredits,
			ProductID: "prod-1", ProductName: "测试算力包", ProductSnapshotAt: now,
			Currency: "CNY", AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY",
			CreditsMicrocredits: 1_000_000, CreatedAt: now, UpdatedAt: now, IdempotencyKey: id,
		}
	}
	first := makeOrder("po-trade-1", "mch-trade-1")
	second := makeOrder("po-trade-2", "mch-trade-2")
	if err := store.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	if err := payment.FulfillPaymentOrder(store, first.MerchantOrderNo, "shared-trade", "n1", now); err != nil {
		t.Fatal(err)
	}
	if err := payment.FulfillPaymentOrder(store, second.MerchantOrderNo, "shared-trade", "n2", now); err == nil {
		t.Fatal("second order must not reuse provider trade no")
	}
	var credited int64
	if err := store.Model(&paymentmodel.PaymentOrder{}).Where("status = ?", paymentdto.PaymentOrderStatusCredited).Count(&credited).Error; err != nil || credited != 1 {
		t.Fatalf("credited=%d err=%v", credited, err)
	}
}

func TestCloseReturnsStockOnce(t *testing.T) {
	store := openPaymentTestStore(t)
	product := billingdto.TopupProduct{ID: "stock-close", Name: "库存包", Kind: billingdto.TopupProductKindCredits, Enabled: true, Currency: "CNY", AmountFen: 100, CreditsMicrocredits: 100, SaleStrategy: billingdto.TopupSaleStrategyInventory, StockTotal: 1, StockRemaining: 0, UpdatedAt: "2026-01-01T00:00:00Z"}
	seedTopupProduct(t, store, product)
	now := time.Now().UTC().Format(time.RFC3339)
	order := paymentmodel.PaymentOrder{
		ID: "po-close-stock", UserID: "u-close", MerchantOrderNo: "mch-close-stock", IdempotencyKey: "idem-close",
		ProductID: product.ID, ProductName: product.Name, ProductKind: paymentdto.ProductKindCredits, ProductSnapshotAt: product.UpdatedAt,
		Status: paymentdto.PaymentOrderStatusPending, StockReserved: true, AmountFen: 100, ChargeAmountFen: 100, Currency: "CNY", ChargeCurrency: "CNY",
		CreditsMicrocredits: 100, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	if err := paymentsvc.MarkPaymentOrderClosedWithStatus(store, order.ID, "CLOSED"); err != nil {
		t.Fatal(err)
	}
	if err := paymentsvc.MarkPaymentOrderClosedWithStatus(store, order.ID, "CLOSED"); err != nil {
		t.Fatal(err)
	}
	if err := store.Table("topup_products").Where("id = ?", product.ID).Take(&product).Error; err != nil {
		t.Fatal(err)
	}
	if product.StockRemaining != 1 {
		t.Fatalf("stock remaining=%d want 1", product.StockRemaining)
	}
}

func TestConcurrentFulfillSameTradeNoOnlyOneCredits(t *testing.T) {
	store := openPaymentTestStore(t)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersdto.User{ID: "u-race-trade", Username: "race-user", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	orders := []paymentmodel.PaymentOrder{
		{ID: "po-race-1", UserID: user.ID, MerchantOrderNo: "mch-race-1", ProviderID: "alipay-page-pay", Status: paymentdto.PaymentOrderStatusPending, ProductKind: paymentdto.ProductKindCredits, ProductID: "prod-1", ProductName: "包", ProductSnapshotAt: now, Currency: "CNY", AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY", CreditsMicrocredits: 500_000, CreatedAt: now, UpdatedAt: now, IdempotencyKey: "r1"},
		{ID: "po-race-2", UserID: user.ID, MerchantOrderNo: "mch-race-2", ProviderID: "alipay-page-pay", Status: paymentdto.PaymentOrderStatusPending, ProductKind: paymentdto.ProductKindCredits, ProductID: "prod-1", ProductName: "包", ProductSnapshotAt: now, Currency: "CNY", AmountFen: 100, ChargeAmountFen: 100, ChargeCurrency: "CNY", CreditsMicrocredits: 500_000, CreatedAt: now, UpdatedAt: now, IdempotencyKey: "r2"},
	}
	for i := range orders {
		if err := store.Create(&orders[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range orders {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			errs[index] = payment.FulfillPaymentOrder(store, orders[index].MerchantOrderNo, "race-trade", "n", now)
		}(i)
	}
	wg.Wait()
	var credited int64
	if err := store.Model(&paymentmodel.PaymentOrder{}).Where("provider_trade_no = ?", "race-trade").Count(&credited).Error; err != nil {
		t.Fatal(err)
	}
	if credited != 1 {
		t.Fatalf("shared trade credited %d orders, errs=%v", credited, errs)
	}
}
