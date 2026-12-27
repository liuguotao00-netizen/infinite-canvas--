package application

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	gateway "mfncanvas/internal/modules/payment/service/gateway"
	"testing"
)

func TestPurchaseSnapshotAndStock(t *testing.T) {
	db := openPaymentTestStore(t)
	if err := db.Exec("INSERT INTO users (id, username, role, status) VALUES (?, ?, 'user', 'active')", "test", "test-user").Error; err != nil {
		t.Fatal(err)
	}
	p := billingdto.TopupProduct{ID: "inventory", Name: "测试", Kind: billingdto.TopupProductKindCredits, Enabled: true, Currency: "CNY", AmountFen: 100, CreditsMicrocredits: 123, SaleStrategy: billingdto.TopupSaleStrategyInventory, StockTotal: 1, StockRemaining: 1, UpdatedAt: "2026-01-01T00:00:00Z"}
	seedTopupProduct(t, db, p)
	o := paymentdto.PaymentOrder{ID: "one", UserID: "test", MerchantOrderNo: "test", IdempotencyKey: "key", ProductID: p.ID, ProductName: p.Name, ProductKind: "credits", ProductSnapshotAt: p.UpdatedAt, AmountFen: 100, ChargeAmountFen: 100, Currency: "CNY", ChargeCurrency: "CNY", CreditsMicrocredits: 124, Status: paymentdto.PaymentOrderStatusCreated}
	if _, err := CreatePaymentOrderWithProduct(db, &o, true, true); err == nil {
		t.Fatal("权益变更仍然扣库")
	}
	o.CreditsMicrocredits = 123
	for range 2 {
		if _, err := CreatePaymentOrderWithProduct(db, &o, true, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Table("topup_products").Where("id = ?", p.ID).Take(&p).Error; err != nil || p.StockRemaining != 0 {
		t.Fatal(err, p.StockRemaining)
	}
	if err := db.Model(&paymentmodel.PaymentOrder{}).Where("id = ?", o.ID).UpdateColumn("credits_microcredits", 0).Error; err != nil {
		t.Fatal(err)
	}
	if err := gateway.FulfillPaymentOrder(db, o.MerchantOrderNo, "trade", "", " "); err == nil {
		t.Fatal("异常订单入账")
	}
	var count int64
	if err := db.Model(&billingdto.CreditLedgerEntry{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal(err, count)
	}
}

func TestOrderSnapshotRequiresVersionAndConsistentConversion(t *testing.T) {
	valid := paymentdto.PaymentOrder{
		ProductKind: paymentdto.ProductKindCredits, ProductSnapshotAt: "2026-01-01T00:00:00Z",
		AmountFen: 100, ChargeAmountFen: 100, Currency: "CNY", ChargeCurrency: "CNY", CreditsMicrocredits: 100,
	}
	if err := gateway.ValidateOrderSnapshot(valid); err != nil {
		t.Fatal(err)
	}
	missingVersion := valid
	missingVersion.ProductSnapshotAt = ""
	if err := gateway.ValidateOrderSnapshot(missingVersion); err == nil {
		t.Fatal("missing product version must fail")
	}
	converted, rate, err := gateway.ConvertPaymentAmount(100, "USD", "CNY", 7_000_000)
	if err != nil {
		t.Fatal(err)
	}
	foreign := valid
	foreign.Currency, foreign.ChargeCurrency, foreign.ChargeAmountFen, foreign.ExchangeRateMicros = "USD", "CNY", converted, rate
	if err := gateway.ValidateOrderSnapshot(foreign); err != nil {
		t.Fatal(err)
	}
	foreign.ChargeAmountFen++
	if err := gateway.ValidateOrderSnapshot(foreign); err == nil {
		t.Fatal("mismatched exchange snapshot must fail")
	}
	membership := paymentdto.PaymentOrder{
		ProductKind: paymentdto.ProductKindMembership, ProductSnapshotAt: "2026-01-01T00:00:00Z",
		AmountFen: 100, ChargeAmountFen: 100, Currency: "CNY", ChargeCurrency: "CNY", MembershipDays: 30, MembershipGroup: "vip",
	}
	if err := gateway.ValidateOrderSnapshot(membership); err != nil {
		t.Fatal(err)
	}
	membership.ProductSnapshotAt = ""
	if err := gateway.ValidateOrderSnapshot(membership); err == nil {
		t.Fatal("membership without version snapshot must fail")
	}
}
