package repository

import (
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"
	"time"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
)

func seedExpiryOrder(t *testing.T, store *Store, id string, status paymentdto.PaymentOrderStatus, expiresAt, updatedAt time.Time, lastError string) {
	t.Helper()
	order := paymentmodel.PaymentOrder{
		ID: id, UserID: "u-expiry", IdempotencyKey: "idem-" + id, MerchantOrderNo: "mch-" + id,
		ProductID: "prod-expiry", ProductName: "过期测试", ProductKind: paymentdto.ProductKindCredits,
		Status: status, ProviderID: "alipay-page-pay",
		ExpiresAt: expiresAt.UTC().Format(time.RFC3339), LastError: lastError,
		CreatedAt: updatedAt.UTC().Format(time.RFC3339), UpdatedAt: updatedAt.UTC().Format(time.RFC3339),
	}
	if err := store.DB().Create(&order).Error; err != nil {
		t.Fatal(err)
	}
}

func TestExpiredPaymentOrderQueueFairnessAndRestoreFencing(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC()

	// 32 笔最早过期订单（其中一笔为 create_failed）+ 第 33 笔稍后过期订单。
	expiredAt := now.Add(-10 * time.Minute)
	for i := 0; i < 32; i++ {
		updatedAt := now.Add(-time.Hour + time.Duration(i)*time.Second)
		status := paymentdto.PaymentOrderStatusPending
		if i == 3 {
			status = paymentdto.PaymentOrderStatusCreateFailed
		}
		seedExpiryOrder(t, store, fmt.Sprintf("ord-%02d", i), status, expiredAt.Add(time.Duration(i)*time.Second), updatedAt, "")
	}
	seedExpiryOrder(t, store, "ord-32", paymentdto.PaymentOrderStatusPending, expiredAt.Add(time.Minute), now.Add(-55*time.Minute), "")

	first, err := store.ClaimExpiredPaymentOrders(32)
	if err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if len(first) != 32 {
		t.Fatalf("first claim = %d orders, want 32", len(first))
	}
	for i, claim := range first {
		if claim.Order.ID == "ord-32" {
			t.Fatalf("first claim must take earliest 32, unexpectedly got ord-32")
		}
		if claim.Order.Status != paymentdto.PaymentOrderStatusClosing {
			t.Fatalf("claimed order %s status = %s, want closing", claim.Order.ID, claim.Order.Status)
		}
		// 模拟 32 笔全部关单失败并恢复。
		restored, restoreErr := store.RestoreExpiredPaymentOrder(claim, "渠道关单失败")
		if restoreErr != nil || !restored {
			t.Fatalf("restore %d/%s restored=%v err=%v", i, claim.Order.ID, restored, restoreErr)
		}
	}

	// create_failed 失败恢复必须保持 create_failed，不得误转 pending。
	createFailed, ok, err := store.GetPaymentOrderByID("ord-03")
	if err != nil || !ok {
		t.Fatalf("reload create_failed order: ok=%v err=%v", ok, err)
	}
	if createFailed.Status != paymentdto.PaymentOrderStatusCreateFailed || createFailed.LastError == "" {
		t.Fatalf("create_failed restore = status %s lastError %q", createFailed.Status, createFailed.LastError)
	}
	pending, _, _ := store.GetPaymentOrderByID("ord-00")
	if pending.Status != paymentdto.PaymentOrderStatusPending || pending.LastError == "" {
		t.Fatalf("pending restore = status %s lastError %q", pending.Status, pending.LastError)
	}

	// 退避窗口内前 32 笔失败订单让出队首，第 33 笔必须能被认领处理（无饥饿）。
	second, err := store.ClaimExpiredPaymentOrders(32)
	if err != nil {
		t.Fatalf("second claim: %v", err)
	}
	if len(second) != 1 || second[0].Order.ID != "ord-32" {
		t.Fatalf("second claim = %+v, want only ord-32 during backoff", second)
	}
	// 旧代次恢复不得覆盖已被接管的订单（fencing）。
	staleRestore, err := store.RestoreExpiredPaymentOrder(first[0], "旧执行者迟到")
	if err != nil || staleRestore {
		t.Fatalf("stale restore must be fenced out, restored=%v err=%v", staleRestore, err)
	}
	claimed32, _, _ := store.GetPaymentOrderByID("ord-32")
	if claimed32.Status != paymentdto.PaymentOrderStatusClosing {
		t.Fatalf("fenced restore changed ord-32 status to %s", claimed32.Status)
	}
	if restored, err := store.RestoreExpiredPaymentOrder(second[0], "当前代次失败"); err != nil || !restored {
		t.Fatalf("current claim restore restored=%v err=%v", restored, err)
	}

	// 退避窗口过后失败订单重新可重试。
	backdated := now.Add(-5 * time.Minute).UTC().Format(time.RFC3339)
	if err := db.Model(&paymentmodel.PaymentOrder{}).Where("id LIKE ?", "ord-%").Update("updated_at", backdated).Error; err != nil {
		t.Fatal(err)
	}
	retry, err := store.ClaimExpiredPaymentOrders(32)
	if err != nil {
		t.Fatalf("retry claim: %v", err)
	}
	if len(retry) == 0 {
		t.Fatal("failed orders must become retryable after backoff")
	}
	for _, claim := range retry {
		if claim.Order.ID == "ord-03" && claim.PreviousStatus != paymentdto.PaymentOrderStatusCreateFailed {
			t.Fatalf("create_failed previous status = %s, want create_failed", claim.PreviousStatus)
		}
	}
}

func TestExpiredPaymentOrderStaleClosingTakeoverAndConcurrentClaim(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	now := time.Now().UTC()

	// 僵死 closing 超过租约可被接管；未超租约的 closing 不可被抢。
	seedExpiryOrder(t, store, "ord-stale-closing", paymentdto.PaymentOrderStatusClosing, now.Add(-10*time.Minute), now.Add(-5*time.Minute), "")
	seedExpiryOrder(t, store, "ord-fresh-closing", paymentdto.PaymentOrderStatusClosing, now.Add(-10*time.Minute), now.Add(-30*time.Second), "")

	claims, err := store.ClaimExpiredPaymentOrders(10)
	if err != nil {
		t.Fatalf("claim stale closing: %v", err)
	}
	if len(claims) != 1 || claims[0].Order.ID != "ord-stale-closing" || claims[0].PreviousStatus != paymentdto.PaymentOrderStatusPending {
		t.Fatalf("stale closing claim = %+v", claims)
	}
	if _, err := store.RestoreExpiredPaymentOrder(claims[0], "重启后接管失败"); err != nil {
		t.Fatalf("restore takeover: %v", err)
	}
	taken, _, _ := store.GetPaymentOrderByID("ord-stale-closing")
	if taken.Status != paymentdto.PaymentOrderStatusPending {
		t.Fatalf("takeover restore status = %s, want pending", taken.Status)
	}
	fresh, _, _ := store.GetPaymentOrderByID("ord-fresh-closing")
	if fresh.Status != paymentdto.PaymentOrderStatusClosing {
		t.Fatalf("fresh closing must not be claimed, status = %s", fresh.Status)
	}

	// 并发 worker 认领同一过期订单仅一个成功。
	seedExpiryOrder(t, store, "ord-race", paymentdto.PaymentOrderStatusPending, now.Add(-time.Minute), now.Add(-time.Hour), "")
	const workers = 8
	var wg sync.WaitGroup
	results := make([][]ExpiredPaymentOrderClaim, workers)
	errs := make([]error, workers)
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			results[index], errs[index] = store.ClaimExpiredPaymentOrders(1)
		}(i)
	}
	close(start)
	wg.Wait()
	total := 0
	for i := range results {
		if errs[i] != nil {
			t.Fatalf("worker %d claim err: %v", i, errs[i])
		}
		total += len(results[i])
		for _, claim := range results[i] {
			if claim.Order.ID != "ord-race" {
				t.Fatalf("worker %d claimed unexpected order %s", i, claim.Order.ID)
			}
		}
	}
	if total != 1 {
		t.Fatalf("concurrent claims = %d, want exactly 1", total)
	}
}
