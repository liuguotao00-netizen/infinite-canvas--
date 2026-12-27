package repository

import (
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
)

// TestCountActiveUnpaidPaymentOrdersIncludesCreateFailed 验证单用户活跃未支付订单统计纳入 create_failed，
// 同时排除已终态订单（credited/closed）与其他用户订单，防止渠道短暂失败时刷单占库存。
func TestCountActiveUnpaidPaymentOrdersIncludesCreateFailed(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC().Format(time.RFC3339)
	exp := time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339)

	statuses := []paymentdto.PaymentOrderStatus{
		paymentdto.PaymentOrderStatusCreated,
		paymentdto.PaymentOrderStatusPending,
		paymentdto.PaymentOrderStatusClosing,
		paymentdto.PaymentOrderStatusCreateFailed,
		paymentdto.PaymentOrderStatusCredited,
		paymentdto.PaymentOrderStatusClosed,
	}
	for i, status := range statuses {
		row := paymentmodel.PaymentOrder{
			ID: fmt.Sprintf("ord-cnt-%d", i), UserID: "u-cnt-1", IdempotencyKey: fmt.Sprintf("k-cnt-%d", i),
			ProductID: "p-1", ProductName: "套餐", ProductKind: paymentdto.ProductKindCredits, ProductSnapshotAt: now,
			AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
			Status: status, ProviderID: "wechat-native", MerchantOrderNo: fmt.Sprintf("m-cnt-%d", i),
			ExpiresAt: exp, CreatedAt: now, UpdatedAt: now,
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	// 插入另一用户的 create_failed 订单，验证不串计。
	other := paymentmodel.PaymentOrder{
		ID: "ord-cnt-other", UserID: "u-cnt-2", IdempotencyKey: "k-cnt-other",
		ProductID: "p-1", ProductName: "套餐", ProductKind: paymentdto.ProductKindCredits, ProductSnapshotAt: now,
		AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
		Status: paymentdto.PaymentOrderStatusCreateFailed, ProviderID: "wechat-native", MerchantOrderNo: "m-cnt-other",
		ExpiresAt: exp, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}

	got, err := store.CountActiveUnpaidPaymentOrdersByUser("u-cnt-1")
	if err != nil {
		t.Fatal(err)
	}
	if got != 4 {
		t.Fatalf("CountActiveUnpaidPaymentOrdersByUser = %d, want 4 (created+pending+closing+create_failed)", got)
	}
}
