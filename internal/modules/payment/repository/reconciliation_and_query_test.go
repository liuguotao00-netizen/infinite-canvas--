package repository

import (
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"
	"time"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	kernel "mfncanvas/internal/platform/kernel"
)

func TestBeginPaymentReconciliationConcurrencyAndHistoryRetention(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC()
	staleBefore := now.Add(-30 * time.Minute).Format(time.RFC3339)

	run1 := &paymentdto.PaymentReconciliationRun{
		ID: "prr-1", ProviderID: "alipay-page-pay", BillDate: "2026-12-20", Kind: "trade_bill",
		Status: "running", StartedAt: now.Format(time.RFC3339), CreatedAt: now.Format(time.RFC3339),
	}
	if err := store.BeginPaymentReconciliation(run1, staleBefore); err != nil {
		t.Fatalf("begin run1: %v", err)
	}

	// 同渠道同日仍在运行中时，再次触发必须返回 409 冲突。
	runDup := &paymentdto.PaymentReconciliationRun{
		ID: "prr-dup", ProviderID: "alipay-page-pay", BillDate: "2026-12-20", Kind: "trade_bill",
		Status: "running", StartedAt: now.Format(time.RFC3339), CreatedAt: now.Format(time.RFC3339),
	}
	if err := store.BeginPaymentReconciliation(runDup, staleBefore); err == nil {
		t.Fatal("expected conflict for concurrent running reconciliation")
	}

	// 完成 run1 并附带一条历史明细。
	run1.Status = "completed"
	run1.CompletedAt = now.Format(time.RFC3339)
	if err := store.CompletePaymentReconciliationRun(run1, []paymentdto.PaymentReconciliationItem{
		{ID: "pri-old", RunID: run1.ID, ProviderID: run1.ProviderID, MerchantOrderNo: "pay-1", Result: "matched", CreatedAt: now.Format(time.RFC3339)},
	}); err != nil {
		t.Fatalf("complete run1: %v", err)
	}

	// 重跑同日对账应成功创建新批次，同时保留 run1 及其历史明细。
	run2 := &paymentdto.PaymentReconciliationRun{
		ID: "prr-2", ProviderID: "alipay-page-pay", BillDate: "2026-12-20", Kind: "trade_bill",
		Status: "running", StartedAt: now.Add(time.Second).Format(time.RFC3339), CreatedAt: now.Add(time.Second).Format(time.RFC3339),
	}
	if err := store.BeginPaymentReconciliation(run2, staleBefore); err != nil {
		t.Fatalf("rerun after completion: %v", err)
	}
	var oldItems int64
	if err := db.Model(&paymentmodel.PaymentReconciliationItem{}).Where("run_id = ?", run1.ID).Count(&oldItems).Error; err != nil {
		t.Fatalf("count old items: %v", err)
	}
	if oldItems != 1 {
		t.Fatalf("expected historical items retained, got %d", oldItems)
	}

	// 模拟 run2 僵死超过 30 分钟后，新批次应自动接管。
	oldStart := now.Add(-45 * time.Minute).Format(time.RFC3339)
	if err := db.Model(&paymentmodel.PaymentReconciliationRun{}).Where("id = ?", run2.ID).Update("started_at", oldStart).Error; err != nil {
		t.Fatalf("age run2: %v", err)
	}
	run3 := &paymentdto.PaymentReconciliationRun{
		ID: "prr-3", ProviderID: "alipay-page-pay", BillDate: "2026-12-20", Kind: "trade_bill",
		Status: "running", StartedAt: now.Add(2 * time.Second).Format(time.RFC3339), CreatedAt: now.Add(2 * time.Second).Format(time.RFC3339),
	}
	if err := store.BeginPaymentReconciliation(run3, staleBefore); err != nil {
		t.Fatalf("takeover stale run: %v", err)
	}
	gotRun2, err := store.GetPaymentReconciliationRun(run2.ID)
	if err != nil || gotRun2 == nil || gotRun2.Status != "failed" {
		t.Fatalf("expected stale run2 marked failed, got %+v err=%v", gotRun2, err)
	}
}

func TestPaymentReconciliationFencingRejectsSupersededAndConcurrentExecutors(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC()
	staleBefore := now.Add(-30 * time.Minute).Format(time.RFC3339)

	// run1 开始后被 30 分钟僵死接管规则标记 failed，run2 成为当前运行批次。
	run1 := &paymentdto.PaymentReconciliationRun{
		ID: "prr-fence-1", ProviderID: "alipay-page-pay", BillDate: "2026-12-21", Kind: "trade_bill",
		Status: "running", StartedAt: now.Add(-45 * time.Minute).Format(time.RFC3339), CreatedAt: now.Add(-45 * time.Minute).Format(time.RFC3339),
	}
	row1 := paymentmodel.PaymentReconciliationRun(*run1)
	if err := db.Create(&row1).Error; err != nil {
		t.Fatal(err)
	}
	run2 := &paymentdto.PaymentReconciliationRun{
		ID: "prr-fence-2", ProviderID: "alipay-page-pay", BillDate: "2026-12-21", Kind: "trade_bill",
		Status: "running", StartedAt: now.Format(time.RFC3339), CreatedAt: now.Format(time.RFC3339),
	}
	if err := store.BeginPaymentReconciliation(run2, staleBefore); err != nil {
		t.Fatalf("begin takeover run: %v", err)
	}

	// 旧执行者迟到直接完成：必须拒绝，不覆盖 failed 终态，也不写入其明细。
	staleRun := *run1
	staleRun.Status = "completed"
	staleRun.Scanned = 9
	staleRun.CompletedAt = now.Add(time.Minute).Format(time.RFC3339)
	if err := store.CompletePaymentReconciliationRun(&staleRun, []paymentdto.PaymentReconciliationItem{
		{ID: "pri-stale", RunID: run1.ID, ProviderID: run1.ProviderID, MerchantOrderNo: "stale-1", Result: "matched", CreatedAt: now.Format(time.RFC3339)},
	}); err == nil {
		t.Fatal("superseded executor complete must be rejected")
	}
	staleRun.Status = "failed"
	staleRun.Error = "迟到失败"
	if err := store.UpdatePaymentReconciliationRun(&staleRun); err == nil {
		t.Fatal("superseded executor failure update must be rejected")
	}
	storedRun1, err := store.GetPaymentReconciliationRun(run1.ID)
	if err != nil || storedRun1 == nil || storedRun1.Status != "failed" || storedRun1.Error == "" {
		t.Fatalf("superseded run mutated: %+v err=%v", storedRun1, err)
	}
	var staleItems int64
	if err := db.Model(&paymentmodel.PaymentReconciliationItem{}).Where("run_id = ?", run1.ID).Count(&staleItems).Error; err != nil || staleItems != 0 {
		t.Fatalf("superseded run items = %d err=%v, want 0", staleItems, err)
	}

	// 同一运行批次的并发完成只能一个成功，另一个 409 且不写明细。
	results := make([][]paymentdto.PaymentReconciliationItem, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			run := *run2
			run.Status = "completed"
			run.Scanned = 1
			run.CompletedAt = now.Add(2 * time.Minute).Format(time.RFC3339)
			items := []paymentdto.PaymentReconciliationItem{{
				ID: "pri-concurrent-" + string(rune('a'+index)), RunID: run2.ID, ProviderID: run2.ProviderID,
				MerchantOrderNo: "concurrent-1", Result: "matched", CreatedAt: now.Format(time.RFC3339),
			}}
			results[index] = items
			errs[index] = store.CompletePaymentReconciliationRun(&run, items)
		}(i)
	}
	close(start)
	wg.Wait()
	successes, failures := 0, 0
	for i, err := range errs {
		if err == nil {
			successes++
		} else {
			failures++
			var appErr *kernel.AppError
			if !errors.As(err, &appErr) || appErr.Status != 409 {
				t.Fatalf("concurrent complete %d err = %v, want 409 conflict", i, err)
			}
		}
	}
	if successes != 1 || failures != 1 {
		t.Fatalf("concurrent completes successes=%d failures=%d errs=%v", successes, failures, errs)
	}
	storedRun2, _ := store.GetPaymentReconciliationRun(run2.ID)
	if storedRun2 == nil || storedRun2.Status != "completed" || storedRun2.Scanned != 1 {
		t.Fatalf("run2 after concurrent complete = %+v", storedRun2)
	}
	var run2Items int64
	if err := db.Model(&paymentmodel.PaymentReconciliationItem{}).Where("run_id = ?", run2.ID).Count(&run2Items).Error; err != nil || run2Items != 1 {
		t.Fatalf("run2 items = %d err=%v, want 1", run2Items, err)
	}
	_ = results
}

func TestPaymentOrderQueryThrottleExpiryAndPaidAtWindow(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	// 1. SavePaymentOrder 禁止改写订单固化期限，刷新收银台只能更新收银台字段与更新时间。
	o1 := paymentdto.PaymentOrder{
		ID: "ord-1", UserID: "u-1", IdempotencyKey: "k-1", ProductID: "p-1", ProductName: "套餐",
		ProductKind: paymentdto.ProductKindCredits, ProductSnapshotAt: nowStr, AmountFen: 100, Currency: "CNY",
		ChargeAmountFen: 100, ChargeCurrency: "CNY", Status: paymentdto.PaymentOrderStatusPending,
		ProviderID: "wechat-native", MerchantOrderNo: "m-1", ExpiresAt: now.Add(5 * time.Minute).Format(time.RFC3339),
		CreatedAt: nowStr, UpdatedAt: nowStr,
	}
	rowO1 := paymentmodel.PaymentOrder(o1)
	if err := db.Create(&rowO1).Error; err != nil {
		t.Fatal(err)
	}
	originalExp := o1.ExpiresAt
	o1.ExpiresAt = now.Add(30 * time.Minute).Format(time.RFC3339)
	o1.CheckoutValue = "weixin://new-checkout"
	o1.CheckoutExpiresAt = originalExp
	if _, err := store.SavePaymentOrder(o1); err != nil {
		t.Fatalf("SavePaymentOrder: %v", err)
	}
	reloaded, ok, err := store.GetPaymentOrderByID(o1.ID)
	if err != nil || !ok || reloaded.ExpiresAt != originalExp || reloaded.CheckoutValue != "weixin://new-checkout" {
		t.Fatalf("expected immutable expires_at=%s and updated checkout, got expires=%s checkout=%q (ok=%v err=%v)", originalExp, reloaded.ExpiresAt, reloaded.CheckoutValue, ok, err)
	}

	// 2. ListPaymentOrdersNeedingQuery 覆盖 created/pending/create_failed，且节流刚查过的订单。
	o2 := o1
	o2.ID, o2.IdempotencyKey, o2.MerchantOrderNo = "ord-2", "k-2", "m-2"
	o2.Status = paymentdto.PaymentOrderStatusCreateFailed
	rowO2 := paymentmodel.PaymentOrder(o2)
	if err := db.Create(&rowO2).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.TouchPaymentOrderQueriedAt(o1.ID, nowStr); err != nil {
		t.Fatal(err)
	}
	needing, err := store.ListPaymentOrdersNeedingQuery(now.Add(-30*time.Second).Format(time.RFC3339), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(needing) != 1 || needing[0].ID != o2.ID {
		t.Fatalf("expected only unqueried create_failed order %s, got %+v", o2.ID, needing)
	}

	// 3. 跨午夜支付单：paid_at 在 12-20 23:59:50Z，credited_at 在 12-21 00:00:05Z，应按 paid_at 归入 12-20 窗口。
	oMidnight := o1
	oMidnight.ID, oMidnight.IdempotencyKey, oMidnight.MerchantOrderNo = "ord-mid", "k-mid", "m-mid"
	oMidnight.Status = paymentdto.PaymentOrderStatusCredited
	oMidnight.PaidAt = "2026-12-20T23:59:50Z"
	oMidnight.CreditedAt = "2026-12-21T00:00:05Z"
	rowOMidnight := paymentmodel.PaymentOrder(oMidnight)
	if err := db.Create(&rowOMidnight).Error; err != nil {
		t.Fatal(err)
	}
	inWindow, err := store.ListCreditedPaymentOrdersBetween("wechat-native", "2026-12-20T00:00:00Z", "2026-12-21T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(inWindow) != 1 || inWindow[0].ID != oMidnight.ID {
		t.Fatalf("expected midnight order matched by paid_at, got %+v", inWindow)
	}
	_ = kernel.Now()
}
