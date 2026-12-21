package application

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	payment "mfncanvas/internal/modules/payment/service/gateway"
)

func seedCreditedOrders(t *testing.T, count int, providerID, creditedAt string) (*gorm.DB, []paymentdto.PaymentOrder) {
	t.Helper()
	store := openPaymentTestStore(t)
	orders := make([]paymentdto.PaymentOrder, 0, count)
	for i := 0; i < count; i++ {
		orders = append(orders, paymentdto.PaymentOrder{
			ID: fmt.Sprintf("ord-%05d", i), UserID: "reconcile-user", MerchantOrderNo: fmt.Sprintf("mch-%05d", i),
			IdempotencyKey: fmt.Sprintf("idem-%05d", i), ProviderID: providerID, ProviderTradeNo: fmt.Sprintf("trade-%05d", i),
			Status: paymentdto.PaymentOrderStatusCredited, ProductKind: paymentdto.ProductKindCredits,
			AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
			CreditedAt: creditedAt, CreatedAt: creditedAt, UpdatedAt: creditedAt,
		})
	}
	for start := 0; start < len(orders); start += 200 {
		end := min(start+200, len(orders))
		chunk := orders[start:end]
		if err := store.CreateInBatches(&chunk, 200).Error; err != nil {
			t.Fatal(err)
		}
	}
	return store, orders
}

func TestListCreditedPaymentOrdersBetweenCoversMoreThanLegacyLimit(t *testing.T) {
	providerID := "alipay-page-pay"
	start, end := "2026-12-18T16:00:00Z", "2026-12-19T16:00:00Z"
	for _, count := range []int{0, 200, 201, 1000} {
		t.Run(fmt.Sprintf("orders-%d", count), func(t *testing.T) {
			store, _ := seedCreditedOrders(t, count, providerID, "2026-12-19T02:00:00Z")
			got, err := paymentrepository.NewStore(store).ListCreditedPaymentOrdersBetween(providerID, start, end)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != count {
				t.Fatalf("credited orders = %d, want %d", len(got), count)
			}
			seen := map[string]bool{}
			for _, order := range got {
				if seen[order.ID] {
					t.Fatalf("duplicate order %s in keyset pagination", order.ID)
				}
				seen[order.ID] = true
			}
		})
	}
}

func TestComparePaymentTradeBillDetectsBothDirectionsAt1000Orders(t *testing.T) {
	providerID := "alipay-page-pay"
	creditedAt := "2026-12-19T02:00:00Z"
	store, _ := seedCreditedOrders(t, 1000, providerID, creditedAt)
	local, err := paymentrepository.NewStore(store).ListCreditedPaymentOrdersBetween(providerID, "2026-12-18T16:00:00Z", "2026-12-19T16:00:00Z")
	if err != nil || len(local) != 1000 {
		t.Fatalf("local credited = %d err=%v", len(local), err)
	}
	svc := New(store, nil)
	run := &paymentdto.PaymentReconciliationRun{ID: "run-1000", ProviderID: providerID, BillDate: "2026-12-19", Kind: "trade_bill"}
	records := make([]payment.BillRecord, 0, len(local)+1)
	for _, order := range local {
		records = append(records, payment.BillRecord{
			MerchantOrderNo: order.MerchantOrderNo, ProviderTradeNo: order.ProviderTradeNo,
			AmountFen: order.ChargeAmountFen, Currency: order.ChargeCurrency, ProviderStatus: "SUCCESS",
		})
	}
	records = append(records, payment.BillRecord{MerchantOrderNo: "mch-extra", ProviderTradeNo: "trade-extra", AmountFen: 100, Currency: "CNY"})

	items, matched, recovered, failed, err := svc.comparePaymentTradeBill(store, context.Background(), run, time.Now(), records, local)
	if err != nil {
		t.Fatal(err)
	}
	if matched != 1000 || recovered != 0 || failed != 1 || len(items) != 1001 {
		t.Fatalf("extra direction: matched=%d recovered=%d failed=%d items=%d", matched, recovered, failed, len(items))
	}
	if items[len(items)-1].Result != "local_order_not_found" || items[len(items)-1].MerchantOrderNo != "mch-extra" {
		t.Fatalf("extra item = %#v", items[len(items)-1])
	}

	// 反向：本地已入账但渠道账单缺失，全部 1000 条都必须检出。
	items, matched, recovered, failed, err = svc.comparePaymentTradeBill(store, context.Background(), run, time.Now(), nil, local)
	if err != nil {
		t.Fatal(err)
	}
	missing := 0
	for _, item := range items {
		if item.Result == "provider_record_missing" {
			missing++
		}
	}
	if matched != 0 || recovered != 0 || failed != 1000 || missing != 1000 {
		t.Fatalf("missing direction: matched=%d recovered=%d failed=%d missing=%d", matched, recovered, failed, missing)
	}
}

func TestReconciliationDetailPaginationReturnsRealTotal(t *testing.T) {
	store := openPaymentTestStore(t)
	svc := New(store, nil)
	now := time.Now().UTC().Format(time.RFC3339)
	run := paymentdto.PaymentReconciliationRun{ID: "run-page", ProviderID: "alipay-page-pay", BillDate: "2026-12-19", Kind: "trade_bill", Status: "running", StartedAt: now, CreatedAt: now}
	if err := paymentrepository.NewStore(store).CreatePaymentReconciliationRun(&run, nil); err != nil {
		t.Fatal(err)
	}
	items := make([]paymentdto.PaymentReconciliationItem, 0, 620)
	for i := 0; i < 620; i++ {
		items = append(items, paymentdto.PaymentReconciliationItem{
			ID: fmt.Sprintf("item-%04d", i), RunID: run.ID, MerchantOrderNo: fmt.Sprintf("mch-%04d", i),
			ProviderID: run.ProviderID, Result: "provider_record_missing", CreatedAt: now,
		})
	}
	run.Status = "completed"
	if err := paymentrepository.NewStore(store).CompletePaymentReconciliationRun(&run, items); err != nil {
		t.Fatal(err)
	}
	_, pageItems, total, page, pageSize, err := svc.AdminPaymentReconciliationDetail(run.ID, "", 2, 100)
	if err != nil {
		t.Fatal(err)
	}
	if total != 620 || len(pageItems) != 100 || page != 2 || pageSize != 100 {
		t.Fatalf("detail total=%d len=%d page=%d pageSize=%d", total, len(pageItems), page, pageSize)
	}
	_, lastItems, _, _, _, err := svc.AdminPaymentReconciliationDetail(run.ID, "", 7, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(lastItems) != 20 {
		t.Fatalf("last page len = %d, want 20", len(lastItems))
	}
}
