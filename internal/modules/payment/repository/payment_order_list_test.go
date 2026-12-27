package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	usersservice "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
)

func TestListPaymentOrdersUsesDirectoryProjection(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC().Format(time.RFC3339)
	if err := db.Exec("INSERT INTO users (id, username, role, status) VALUES (?, ?, 'user', 'active')", "u-pay", "alice-pay").Error; err != nil {
		t.Fatal(err)
	}
	order := paymentmodel.PaymentOrder{
		ID: "po-1", UserID: "u-pay", IdempotencyKey: "idem-1", ProductID: "prod-1", ProductName: "积分包",
		ProductKind: paymentdto.ProductKindCredits, ProductSnapshotAt: now, AmountFen: 100, Currency: "CNY",
		ChargeAmountFen: 100, ChargeCurrency: "CNY", Status: paymentdto.PaymentOrderStatusPending,
		MerchantOrderNo: "mch-1", CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}

	if _, _, err := store.ListPaymentOrders(nil, kernel.Query{}, ""); err == nil {
		t.Fatal("admin list must fail without directory projection")
	}

	items, total, err := store.ListPaymentOrders(usersservice.Directory(db), kernel.Query{Keyword: "alice-pay", Page: 1, PageSize: 20}, "")
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(items) != 1 || items[0].UserDisplayName != "alice-pay" {
		t.Fatalf("admin search=%+v total=%d", items, total)
	}

	mine, mineTotal, err := store.ListPaymentOrders(nil, kernel.Query{Page: 1, PageSize: 20}, "u-pay")
	if err != nil || mineTotal != 1 || len(mine) != 1 {
		t.Fatalf("my list=%+v total=%d err=%v", mine, mineTotal, err)
	}
}
