package application

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"gorm.io/gorm"

	paymentrepository "mfncanvas/internal/modules/payment/repository"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/observability"
)

const (
	paymentWorkerPanicBackoff      = time.Second
	paymentWorkerLockNotifications = "notifications"
	paymentWorkerLockReconcile     = "reconcile_orders"
	paymentWorkerLockDailyBill     = "daily_trade_bill"
)

// RunWorker 运行支付通知消费、过期关单、待支付补查与 T+1 日账单对账循环。
// 所有子循环共享同一 context，单子循环发生 panic 时捕获恢复并按退避自动重启直至 ctx.Done()，
// 返回前等待全部子循环退出，便于优雅关停。
func (svc Service) RunWorker(ctx context.Context) error {
	store := svc.store
	var wg sync.WaitGroup
	run := func(loop func(context.Context)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runPaymentWorkerLoop(ctx, paymentWorkerPanicBackoff, loop)
		}()
	}
	run(func(v0 context.Context) { runPaymentNotificationLoop(store, v0) })
	run(func(v0 context.Context) { svc.runPaymentReconcileLoop(store, v0) })
	run(func(v0 context.Context) { svc.runDailyPaymentReconciliationLoop(store, v0) })
	wg.Wait()
	return nil
}

func runPaymentWorkerLoop(ctx context.Context, backoff time.Duration, loop func(context.Context)) {
	if backoff <= 0 {
		backoff = paymentWorkerPanicBackoff
	}
	for ctx.Err() == nil {
		panicked := false
		func() {
			defer observability.RecoverGoroutine("payment_worker", func(any) {
				panicked = true
			})
			loop(ctx)
		}()
		if !panicked || ctx.Err() != nil {
			return
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// runWithPaymentWorkerLock 统一复用 platform/database.TryWithAdvisoryLock 保证多实例下同一支付后台周期互斥执行；
// 若已被其他实例持有则静默跳过本轮，若 ctx 已取消则立即退出。
func runWithPaymentWorkerLock(store *gorm.DB, ctx context.Context, lockName string, fn func(context.Context)) {
	if ctx.Err() != nil {
		return
	}
	_, err := database.TryWithAdvisoryLock(ctx, store, "payment-worker:"+lockName, func(lockCtx context.Context) error {
		if fn != nil {
			fn(lockCtx)
		}
		return nil
	})
	if err != nil && ctx.Err() == nil {
		slog.Warn(fmt.Sprintf("payment worker advisory lock failed: lock=%s err=%v", lockName, err))
	}
}

func runPaymentNotificationLoop(store *gorm.DB, ctx context.Context) {
	runWithPaymentWorkerLock(store, ctx, paymentWorkerLockNotifications, func(runCtx context.Context) {
		drainPaymentNotifications(store, runCtx)
	})
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runWithPaymentWorkerLock(store, ctx, paymentWorkerLockNotifications, func(runCtx context.Context) {
				drainPaymentNotifications(store, runCtx)
			})
		}
	}
}

func (svc Service) runPaymentReconcileLoop(store *gorm.DB, ctx context.Context) {
	runWithPaymentWorkerLock(store, ctx, paymentWorkerLockReconcile, func(runCtx context.Context) {
		svc.reconcileExpiredPaymentOrders(store, runCtx)
	})
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runWithPaymentWorkerLock(store, ctx, paymentWorkerLockReconcile, func(runCtx context.Context) {
				svc.reconcileExpiredPaymentOrders(store, runCtx)
				if runCtx.Err() != nil {
					return
				}
				if _, err := svc.AdminSyncPendingPaymentOrdersContext(runCtx, 32); err != nil && runCtx.Err() == nil {
					slog.Warn(fmt.Sprintf("payment pending sync failed: %v", err))
				}
			})
		}
	}
}

func (svc Service) runDailyPaymentReconciliationLoop(store *gorm.DB, ctx context.Context) {
	runWithPaymentWorkerLock(store, ctx, paymentWorkerLockDailyBill, func(runCtx context.Context) {
		svc.maybeRunDailyPaymentReconciliation(store, runCtx)
	})
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runWithPaymentWorkerLock(store, ctx, paymentWorkerLockDailyBill, func(runCtx context.Context) {
				svc.maybeRunDailyPaymentReconciliation(store, runCtx)
			})
		}
	}
}

func drainPaymentNotifications(store *gorm.DB, ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	items, err := paymentrepository.NewStore(store).WithContext(ctx).PendingPaymentNotifications(32)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn(fmt.Sprintf("payment notification query failed: %v", err))
		}
		return
	}
	for i := range items {
		if ctx.Err() != nil {
			return
		}
		item := &items[i]
		if err := processPaymentNotification(store, item); err != nil {
			delay := time.Duration(math.Pow(2, math.Min(float64(item.Attempts), 8))) * 5 * time.Second
			_ = paymentrepository.NewStore(store).RetryPaymentNotification(item.ID, err.Error(), time.Now().Add(delay))
		}
	}
}
