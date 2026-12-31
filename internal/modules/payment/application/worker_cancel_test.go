package application

import (
	"context"
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"sync/atomic"
	"testing"
	"time"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/observability"
)

// TestPaymentWorkerStopsOnContextCancel 验证 worker 在根 ctx 取消后及时退出，不泄漏 goroutine。
func TestPaymentWorkerStopsOnContextCancel(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := New(store, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan error, 1)
	go func() { done <- svc.RunWorker(ctx) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunWorker returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("payment worker did not stop after context cancel")
	}
}

// TestPaymentWorkerLoopRecoversFromPanicAndRestartsUntilCancel 验证支付后台子循环遇 panic 后
// 被捕获恢复、递增指标并退避重启，直到 ctx 取消后立即停止。
func TestPaymentWorkerLoopRecoversFromPanicAndRestartsUntilCancel(t *testing.T) {
	metrics := observability.NewMetrics()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var attempts atomic.Int32
	restarted := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		runPaymentWorkerLoop(ctx, 10*time.Millisecond, func(loopCtx context.Context) {
			if attempts.Add(1) == 1 {
				panic("payment loop panic")
			}
			close(restarted)
			<-loopCtx.Done()
		})
	}()

	select {
	case <-restarted:
	case <-time.After(time.Second):
		t.Fatalf("payment worker loop did not restart after panic, attempts=%d", attempts.Load())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("payment worker loop did not exit after cancel")
	}
	if got := metrics.SampleValue("mfncanvas_goroutine_panics_total", map[string]string{"component": "payment_worker"}); got != 1 {
		t.Fatalf("mfncanvas_goroutine_panics_total{payment_worker} = %v, want 1", got)
	}
}

// MED-19：验证多实例下统一复用 platform/database.TryWithAdvisoryLock 严格互斥，且释放后下个周期可重新获取。
func TestPaymentWorkerAdvisoryLockPreventsConcurrentRun(t *testing.T) {
	store := openPaymentTestStore(t)
	lockKey := "payment-worker:" + paymentWorkerLockReconcile

	entered := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		acquired, err := database.TryWithAdvisoryLock(context.Background(), store, lockKey, func(context.Context) error {
			close(entered)
			<-release
			return nil
		})
		if err != nil {
			firstDone <- err
			return
		}
		if !acquired {
			firstDone <- fmt.Errorf("first worker did not acquire lock")
			return
		}
		firstDone <- nil
	}()

	<-entered
	var secondRan atomic.Bool
	acquiredSecond, err := database.TryWithAdvisoryLock(context.Background(), store, lockKey, func(context.Context) error {
		secondRan.Store(true)
		return nil
	})
	if err != nil {
		close(release)
		t.Fatalf("second TryWithAdvisoryLock err=%v", err)
	}
	if acquiredSecond || secondRan.Load() {
		close(release)
		t.Fatalf("second worker must not acquire held lock: acquired=%v ran=%v", acquiredSecond, secondRan.Load())
	}

	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first worker err=%v", err)
	}

	var thirdRan atomic.Bool
	acquiredThird, err := database.TryWithAdvisoryLock(context.Background(), store, lockKey, func(context.Context) error {
		thirdRan.Store(true)
		return nil
	})
	if err != nil || !acquiredThird || !thirdRan.Load() {
		t.Fatalf("third worker should acquire released lock: acquired=%v ran=%v err=%v", acquiredThird, thirdRan.Load(), err)
	}
}

// MED-19：验证关停期 ctx 取消后 reconcileExpiredPaymentOrders 立即停止，绝不继续调用 closePaymentOrder。
func TestReconcileExpiredPaymentOrdersStopsImmediatelyOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var closeCalls atomic.Int32
	provider := &lifecycleTestProvider{
		descriptor: payment.Descriptor{
			ID: "alipay-page-pay", PluginID: "official-payment-alipay-page", PluginVersion: "2.0.0", Name: "支付宝", CheckoutMode: "redirect",
		},
		closeFn: func(request payment.CloseRequest) (payment.Result, error) {
			if closeCalls.Add(1) == 1 {
				cancel()
			}
			return payment.Result{MerchantOrderNo: request.MerchantOrderNo, Closed: true, ProviderStatus: "CLOSED"}, nil
		},
	}
	fixture := newPaymentLifecycleFixture(t, provider, "", "")
	now := time.Now().UTC()
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("cancel-expire-%02d", i)
		order := fixture.newOrder(id, "idem-"+id, paymentdto.PaymentOrderStatusPending, now.Add(-5*time.Minute).Format(time.RFC3339))
		order.MerchantOrderNo = fmt.Sprintf("mch-cancel-%02d", i)
		order.CreatedAt = now.Add(-time.Hour + time.Duration(i)*time.Second).Format(time.RFC3339)
		order.UpdatedAt = order.CreatedAt
		if err := fixture.store.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
	}

	// 已取消的 ctx 调用必须直接返回，一次都不调 closePaymentOrder。
	canceledCtx, cancelAlready := context.WithCancel(context.Background())
	cancelAlready()
	fixture.svc.reconcileExpiredPaymentOrders(fixture.store, canceledCtx)
	if closeCalls.Load() != 0 {
		t.Fatalf("canceled ctx called closePaymentOrder %d times, want 0", closeCalls.Load())
	}

	// 处理第 1 笔时触发 cancel()，剩余 4 笔必须立即中止不再调用 closePaymentOrder。
	fixture.svc.reconcileExpiredPaymentOrders(fixture.store, ctx)
	if got := closeCalls.Load(); got != 1 {
		t.Fatalf("closePaymentOrder called %d times after cancel, want exactly 1", got)
	}
}
