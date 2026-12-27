package application

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	payment "mfncanvas/internal/modules/payment/service/gateway"
)

func TestReconcileExpiredPaymentOrdersFairQueueAndCreateFailedRestore(t *testing.T) {
	var mu sync.Mutex
	closeCounts := map[string]int{}
	provider := &lifecycleTestProvider{
		descriptor: payment.Descriptor{
			ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "2.0.0", Name: "支付宝", CheckoutMode: "redirect",
		},
		queryFn: func(request payment.QueryRequest) (payment.Result, error) {
			return payment.Result{MerchantOrderNo: request.MerchantOrderNo}, nil
		},
		closeFn: func(request payment.CloseRequest) (payment.Result, error) {
			mu.Lock()
			closeCounts[request.MerchantOrderNo]++
			mu.Unlock()
			if request.MerchantOrderNo != "mch-expire-33" {
				return payment.Result{}, errors.New("渠道暂时不可用")
			}
			return payment.Result{MerchantOrderNo: request.MerchantOrderNo, Closed: true, ProviderStatus: "CLOSED"}, nil
		},
	}
	fixture := newPaymentLifecycleFixture(t, provider, "", "")
	now := time.Now().UTC()
	for i := 0; i < 33; i++ {
		id := fmt.Sprintf("expire-%02d", i+1)
		order := fixture.newOrder(id, "idem-"+id, paymentdto.PaymentOrderStatusPending, now.Add(-5*time.Minute).Add(time.Duration(i)*time.Second).Format(time.RFC3339))
		order.MerchantOrderNo = fmt.Sprintf("mch-expire-%02d", i+1)
		if i == 1 {
			order.Status = paymentdto.PaymentOrderStatusCreateFailed
		}
		order.CreatedAt = now.Add(-time.Hour + time.Duration(i)*time.Second).Format(time.RFC3339)
		order.UpdatedAt = order.CreatedAt
		if err := fixture.store.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
	}

	// 第一轮：最早 32 笔全部失败并恢复原状态；第 33 笔尚未被认领。
	fixture.svc.reconcileExpiredPaymentOrders(fixture.store, context.Background())
	repo := paymentrepository.NewStore(fixture.store)
	for i := 0; i < 32; i++ {
		id := fmt.Sprintf("expire-%02d", i+1)
		stored, ok, err := repo.GetPaymentOrderByID(id)
		if err != nil || !ok {
			t.Fatalf("reload %s: ok=%v err=%v", id, ok, err)
		}
		want := paymentdto.PaymentOrderStatusPending
		if i == 1 {
			want = paymentdto.PaymentOrderStatusCreateFailed
		}
		if stored.Status != want || stored.LastError == "" {
			t.Fatalf("%s restore = status %s lastError %q, want %s with error", id, stored.Status, stored.LastError, want)
		}
	}
	last, _, _ := repo.GetPaymentOrderByID("expire-33")
	if last.Status != paymentdto.PaymentOrderStatusPending {
		t.Fatalf("expire-33 before rotation = %s, want pending", last.Status)
	}
	mu.Lock()
	lastClosed := closeCounts["mch-expire-33"]
	mu.Unlock()
	if lastClosed != 0 {
		t.Fatalf("expire-33 must not be processed before earliest 32 failed batch, close calls=%d", lastClosed)
	}

	// 第二轮：前 32 笔在退避窗口内让出，第 33 笔必须被处理并关闭。
	fixture.svc.reconcileExpiredPaymentOrders(fixture.store, context.Background())
	last, _, _ = repo.GetPaymentOrderByID("expire-33")
	if last.Status != paymentdto.PaymentOrderStatusClosed || last.ClosedAt == "" {
		t.Fatalf("expire-33 status=%s closedAt=%q, want closed", last.Status, last.ClosedAt)
	}
	mu.Lock()
	lastClosed = closeCounts["mch-expire-33"]
	mu.Unlock()
	if lastClosed != 1 {
		t.Fatalf("expire-33 close calls = %d, want 1", lastClosed)
	}

	// 退避窗口过后失败订单重新可重试，且状态仍按原状态恢复。
	backdated := now.Add(-5 * time.Minute).Format(time.RFC3339)
	if err := fixture.store.Model(&paymentmodel.PaymentOrder{}).Where("id = ?", "expire-01").Update("updated_at", backdated).Error; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	before := closeCounts["mch-expire-01"]
	mu.Unlock()
	fixture.svc.reconcileExpiredPaymentOrders(fixture.store, context.Background())
	mu.Lock()
	after := closeCounts["mch-expire-01"]
	mu.Unlock()
	if after <= before {
		t.Fatalf("failed order must be retried after backoff, close calls before=%d after=%d", before, after)
	}
}

func TestReconcileExpiredPaymentOrdersTakeoverAndConcurrentWorkers(t *testing.T) {
	t.Run("stale closing after restart closes on takeover", func(t *testing.T) {
		provider := &lifecycleTestProvider{
			descriptor: payment.Descriptor{
				ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "2.0.0", Name: "支付宝", CheckoutMode: "redirect",
			},
		}
		fixture := newPaymentLifecycleFixture(t, provider, "", "")
		now := time.Now().UTC()
		order := fixture.newOrder("restart-closing", "idem-restart-closing", paymentdto.PaymentOrderStatusPending, now.Add(-5*time.Minute).Format(time.RFC3339))
		order.Status = paymentdto.PaymentOrderStatusClosing
		order.UpdatedAt = now.Add(-3 * time.Minute).Format(time.RFC3339)
		if err := fixture.store.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
		fixture.svc.reconcileExpiredPaymentOrders(fixture.store, context.Background())
		stored, _, _ := paymentrepository.NewStore(fixture.store).GetPaymentOrderByID(order.ID)
		if stored.Status != paymentdto.PaymentOrderStatusClosed {
			t.Fatalf("takeover stale closing status = %s, want closed", stored.Status)
		}
	})

	t.Run("stale closing takeover failure restores pending", func(t *testing.T) {
		provider := &lifecycleTestProvider{
			descriptor: payment.Descriptor{
				ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "2.0.0", Name: "支付宝", CheckoutMode: "redirect",
			},
			closeFn: func(request payment.CloseRequest) (payment.Result, error) {
				return payment.Result{}, errors.New("渠道关单失败")
			},
		}
		fixture := newPaymentLifecycleFixture(t, provider, "", "")
		now := time.Now().UTC()
		order := fixture.newOrder("restart-closing-fail", "idem-restart-closing-fail", paymentdto.PaymentOrderStatusPending, now.Add(-5*time.Minute).Format(time.RFC3339))
		order.Status = paymentdto.PaymentOrderStatusClosing
		order.UpdatedAt = now.Add(-3 * time.Minute).Format(time.RFC3339)
		if err := fixture.store.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
		fixture.svc.reconcileExpiredPaymentOrders(fixture.store, context.Background())
		stored, _, _ := paymentrepository.NewStore(fixture.store).GetPaymentOrderByID(order.ID)
		if stored.Status != paymentdto.PaymentOrderStatusPending || stored.LastError == "" {
			t.Fatalf("takeover failure restore = status %s lastError %q", stored.Status, stored.LastError)
		}
	})

	t.Run("concurrent workers close each expired order once", func(t *testing.T) {
		var mu sync.Mutex
		closeCounts := map[string]int{}
		provider := &lifecycleTestProvider{
			descriptor: payment.Descriptor{
				ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "2.0.0", Name: "支付宝", CheckoutMode: "redirect",
			},
			closeFn: func(request payment.CloseRequest) (payment.Result, error) {
				mu.Lock()
				closeCounts[request.MerchantOrderNo]++
				mu.Unlock()
				return payment.Result{MerchantOrderNo: request.MerchantOrderNo, Closed: true, ProviderStatus: "CLOSED"}, nil
			},
		}
		fixture := newPaymentLifecycleFixture(t, provider, "", "")
		now := time.Now().UTC()
		for i := 0; i < 10; i++ {
			id := fmt.Sprintf("concurrent-expire-%02d", i)
			order := fixture.newOrder(id, "idem-"+id, paymentdto.PaymentOrderStatusPending, now.Add(-time.Minute).Add(time.Duration(i)*time.Second).Format(time.RFC3339))
			order.MerchantOrderNo = fmt.Sprintf("mch-concurrent-%02d", i)
			order.CreatedAt = now.Add(-time.Hour).Format(time.RFC3339)
			order.UpdatedAt = order.CreatedAt
			if err := fixture.store.Create(&order).Error; err != nil {
				t.Fatal(err)
			}
		}
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				fixture.svc.reconcileExpiredPaymentOrders(fixture.store, context.Background())
			}()
		}
		wg.Wait()
		repo := paymentrepository.NewStore(fixture.store)
		for i := 0; i < 10; i++ {
			id := fmt.Sprintf("concurrent-expire-%02d", i)
			stored, _, _ := repo.GetPaymentOrderByID(id)
			if stored.Status != paymentdto.PaymentOrderStatusClosed {
				t.Fatalf("%s status = %s, want closed", id, stored.Status)
			}
			mu.Lock()
			count := closeCounts[fmt.Sprintf("mch-concurrent-%02d", i)]
			mu.Unlock()
			if count != 1 {
				t.Fatalf("%s close calls = %d, want 1", id, count)
			}
		}
	})
}
