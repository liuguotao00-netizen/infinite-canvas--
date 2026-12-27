package application

import (
	"errors"
	"testing"
	"time"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	kernel "mfncanvas/internal/platform/kernel"
)

func TestClosedOrderPaidCreatesIdempotentAnomalyWithoutReconciliationRun(t *testing.T) {
	merchant := "mch-closed-paid"
	store := openPaymentTestStore(t)
	now := time.Now().UTC().Format(time.RFC3339)
	order := paymentmodel.PaymentOrder{
		ID: "ord-" + merchant, UserID: "anomaly-user", IdempotencyKey: "idem-" + merchant,
		MerchantOrderNo: merchant, ProviderID: "alipay-page-pay", ProviderConfigID: "cfg-v1",
		Status: paymentdto.PaymentOrderStatusClosed, ProductKind: paymentdto.ProductKindCredits,
		AmountFen: 1990, Currency: "CNY", ChargeAmountFen: 1990, ChargeCurrency: "CNY",
		ClosedAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := payment.FulfillPaymentOrder(store, merchant, "trade-closed-1", "notify:closed", now); err != nil {
			t.Fatalf("fulfill closed order #%d: %v", i, err)
		}
	}
	var anomalies []paymentmodel.PaymentAnomaly
	if err := store.Where("order_id = ? AND kind = ?", merchant, paymentdto.PaymentAnomalyKindClosedOrderPaid).Find(&anomalies).Error; err != nil {
		t.Fatal(err)
	}
	if len(anomalies) != 1 {
		t.Fatalf("anomaly count = %d, want 1", len(anomalies))
	}
	a := anomalies[0]
	if a.Status != paymentdto.PaymentAnomalyStatusOpen || a.ProviderID != "alipay-page-pay" || a.ConfigID != "cfg-v1" ||
		a.ProviderTradeNo != "trade-closed-1" || a.AmountFen != 1990 || a.Currency != "CNY" || a.OrderID != merchant {
		t.Fatalf("anomaly = %#v", a)
	}
	var updated paymentmodel.PaymentOrder
	if err := store.Where("id = ?", order.ID).First(&updated).Error; err != nil {
		t.Fatal(err)
	}
	if updated.PaidAt != now || updated.ProviderTradeNo != "trade-closed-1" || updated.LastError == "" {
		t.Fatalf("closed order updates = %#v", updated)
	}
	var legacyRuns int64
	if err := store.Model(&paymentmodel.PaymentReconciliationRun{}).Where("kind = ?", "closed_paid_anomaly").Count(&legacyRuns).Error; err != nil {
		t.Fatal(err)
	}
	if legacyRuns != 0 {
		t.Fatalf("legacy closed_paid_anomaly run count = %d, want 0", legacyRuns)
	}
}

func TestPaymentAnomalyAdminListDetailResolveAndAudit(t *testing.T) {
	store := openPaymentTestStore(t)
	now := time.Now().UTC().Format(time.RFC3339)
	row := paymentmodel.PaymentAnomaly{
		ID: "pan-1", ProviderID: "wechat-native", ConfigID: "cfg-1", OrderID: "mch-anomaly-1",
		Kind: paymentdto.PaymentAnomalyKindClosedOrderPaid, ProviderTradeNo: "wx-trade-1",
		AmountFen: 500, Currency: "CNY", Status: paymentdto.PaymentAnomalyStatusOpen,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	row2 := paymentmodel.PaymentAnomaly{
		ID: "pan-2", ProviderID: "alipay-page-pay", ConfigID: "cfg-2", OrderID: "mch-anomaly-2",
		Kind: paymentdto.PaymentAnomalyKindClosedOrderPaid, ProviderTradeNo: "ali-trade-2",
		AmountFen: 800, Currency: "CNY", Status: paymentdto.PaymentAnomalyStatusOpen,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&row2).Error; err != nil {
		t.Fatal(err)
	}
	svc := New(store, nil)

	list, err := svc.AdminListPaymentAnomalies(paymentsvc.PaymentAnomalyQuery{Status: "open", ProviderID: "wechat-native", OrderID: "mch-anomaly-1", From: time.Now().UTC().Format("2006-01-02"), To: time.Now().UTC().Format("2006-01-02"), Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if list.Total != 1 || len(list.Items) != 1 || list.Page != 1 || list.PageSize != 20 || list.Items[0].ID != "pan-1" {
		t.Fatalf("list = %#v", list)
	}
	if _, err := svc.AdminListPaymentAnomalies(paymentsvc.PaymentAnomalyQuery{Status: "bogus"}); err == nil {
		t.Fatal("invalid status filter must be rejected")
	}
	if _, err := svc.AdminListPaymentAnomalies(paymentsvc.PaymentAnomalyQuery{From: "2026/01/01"}); err == nil {
		t.Fatal("invalid date filter must be rejected")
	}
	detail, err := svc.AdminPaymentAnomaly("pan-1")
	if err != nil || detail.ID != "pan-1" || detail.OrderID != "mch-anomaly-1" {
		t.Fatalf("detail = %#v err=%v", detail, err)
	}
	if _, err := svc.AdminPaymentAnomaly("missing"); err == nil {
		t.Fatal("missing anomaly must fail")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 404 {
			t.Fatalf("missing anomaly error = %#v", err)
		}
	}

	// 缺备注 / 非法枚举必须 400。
	badRequests := []paymentsvc.ResolvePaymentAnomalyRequest{
		{Status: "resolved", Resolution: "manual_refund", ResolutionNote: "   "},
		{Status: "open", Resolution: "manual_refund", ResolutionNote: "ok"},
		{Status: "resolved", Resolution: "bogus", ResolutionNote: "ok"},
	}
	for _, req := range badRequests {
		if _, err := svc.AdminResolvePaymentAnomaly("admin-1", "pan-1", req); err == nil {
			t.Fatalf("request %#v should fail", req)
		}
	}
	resolved, err := svc.AdminResolvePaymentAnomaly("admin-1", "pan-1", paymentsvc.ResolvePaymentAnomalyRequest{
		Status: "resolved", Resolution: "manual_refund", ResolutionNote: "已线下退款", ExternalRefundNo: "RF-123",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Status != "resolved" || resolved.Resolution != "manual_refund" || resolved.ResolutionNote != "已线下退款" ||
		resolved.ExternalRefundNo != "RF-123" || resolved.ResolvedBy != "admin-1" || resolved.ResolvedAt == "" {
		t.Fatalf("resolved = %#v", resolved)
	}
	// 非 open 再次处理必须 409。
	if _, err := svc.AdminResolvePaymentAnomaly("admin-1", "pan-1", paymentsvc.ResolvePaymentAnomalyRequest{
		Status: "ignored", Resolution: "waived", ResolutionNote: "重复",
	}); err == nil {
		t.Fatal("resolved anomaly must be rejected")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 409 {
			t.Fatalf("repeat resolve error = %#v", err)
		}
	}
	var auditCount int64
	if err := store.Table("admin_audit_events").Where("action = ? AND target_id = ?", "payment_anomaly.resolve", "pan-1").Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("audit count = %d, want 1", auditCount)
	}
	// 第二次处理 ignored 成功且独立审计。
	resolved2, err := svc.AdminResolvePaymentAnomaly("admin-2", "pan-2", paymentsvc.ResolvePaymentAnomalyRequest{
		Status: "ignored", Resolution: "waived", ResolutionNote: "确认忽略",
	})
	if err != nil || resolved2.Status != "ignored" || resolved2.Resolution != "waived" {
		t.Fatalf("resolved2 = %#v err=%v", resolved2, err)
	}
	// 列表分页真实 total。
	page, err := svc.AdminListPaymentAnomalies(paymentsvc.PaymentAnomalyQuery{Page: 1, PageSize: 1})
	if err != nil || page.Total != 2 || len(page.Items) != 1 || page.PageSize != 1 {
		t.Fatalf("paged list = %#v err=%v", page, err)
	}
	// 仓储层幂等创建同 order+kind 不重复。
	repo := paymentrepository.NewStore(store)
	created, err := repo.CreatePaymentAnomalyTx(nil, &paymentdto.PaymentAnomaly{
		ID: "pan-dup", ProviderID: "wechat-native", OrderID: "mch-anomaly-1", Kind: paymentdto.PaymentAnomalyKindClosedOrderPaid,
		AmountFen: 500, Currency: "CNY", Status: paymentdto.PaymentAnomalyStatusOpen, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil || created == nil || created.ID != "pan-1" {
		t.Fatalf("idempotent create = %#v err=%v", created, err)
	}
}
