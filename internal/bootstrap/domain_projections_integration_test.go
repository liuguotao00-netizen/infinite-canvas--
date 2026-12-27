package bootstrap

import (
	"context"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	logsdto "mfncanvas/internal/modules/logs/dto"
	paymentapplication "mfncanvas/internal/modules/payment/application"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"
)

func TestActivityOwnerAndLocalDay(t *testing.T) {
	db := testdb.OpenTestDB(t)
	for i, owner := range []string{"alice", "alice", "bob", "alice"} {
		at := []string{"2026-03-01T22:00:00Z", "2026-03-02T01:00:00Z", "2026-03-01T04:00:00Z", "2026-03-03T00:00:00Z"}[i]
		if err := db.Create(&canvasmodel.CanvasProject{ID: string(rune('a' + i)), OwnerKey: owner, UpdatedAt: at}).Error; err != nil {
			t.Fatal(err)
		}
	}
	from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	f := logsdto.AnalyticsFilter{From: from, To: from.Add(48 * time.Hour), Location: time.FixedZone("UTC+8", 8*3600)}
	rows, _ := newAnalyticsService(db).AnalyticsUserExtras(context.Background(), f, []string{"alice", "alice"})
	if len(rows) != 1 || rows["alice"].CanvasDays != 1 {
		t.Fatalf("local days=%+v", rows)
	}
	f.Location = time.UTC
	rows, _ = newAnalyticsService(db).AnalyticsUserExtras(context.Background(), f, []string{"alice"})
	if rows["alice"].CanvasDays != 2 {
		t.Fatalf("UTC days=%+v", rows)
	}
}

func TestOrderInsertFailureRollsBackStock(t *testing.T) {
	db := testdb.OpenTestDB(t)
	if err := db.Exec("INSERT INTO users (id, username, role, status) VALUES (?, ?, 'user', 'active')", "alice", "alice-order").Error; err != nil {
		t.Fatal(err)
	}
	snapshot := "2026-01-01T00:00:00Z"
	product := billingmodel.TopupProduct{ID: "atomic-product", Enabled: true, Kind: billingdto.TopupProductKindCredits, Currency: "CNY", AmountFen: 100, CreditsMicrocredits: 1000, SaleStrategy: billingdto.TopupSaleStrategyInventory, StockRemaining: 2, StockTotal: 2, UpdatedAt: snapshot}
	if err := db.Create(&product).Error; err != nil {
		t.Fatal(err)
	}
	seedOrder := paymentmodel.PaymentOrder{ID: "atomic-order", ProductID: product.ID, ProductName: product.Name, ProductKind: string(product.Kind), ProductSnapshotAt: snapshot, UserID: "alice", AmountFen: 100, ChargeAmountFen: 100, Currency: "CNY", ChargeCurrency: "CNY", CreditsMicrocredits: 1000}
	if err := db.Create(&seedOrder).Error; err != nil {
		t.Fatal(err)
	}
	order := paymentdto.PaymentOrder{ID: "atomic-order", ProductID: product.ID, ProductName: product.Name, ProductKind: string(product.Kind), ProductSnapshotAt: snapshot, UserID: "alice", AmountFen: 100, ChargeAmountFen: 100, Currency: "CNY", ChargeCurrency: "CNY", CreditsMicrocredits: 1000, IdempotencyKey: "new-key"}
	if _, err := paymentapplication.CreatePaymentOrderWithProduct(db, &order, true, true); err == nil || !order.StockReserved {
		t.Fatalf("expected insert failure after reservation: %v", err)
	}
	var saved billingmodel.TopupProduct
	if err := db.First(&saved, "id = ?", product.ID).Error; err != nil || saved.StockRemaining != 2 {
		t.Fatalf("stock=%d err=%v", saved.StockRemaining, err)
	}
}
