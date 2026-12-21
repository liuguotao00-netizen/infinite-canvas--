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
)

// RunWorker 运行支付通知消费、过期关单、待支付补查与 T+1 日账单对账循环。
// 所有子循环共享同一 context，返回前等待子循环全部退出，便于优雅关停。
func (svc Service) RunWorker(ctx context.Context) error {
	store := svc.store
	var wg sync.WaitGroup
	run := func(loop func(context.Context)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			loop(ctx)
		}()
	}
	run(func(v0 context.Context) { runPaymentNotificationLoop(store, v0) })
	run(func(v0 context.Context) { svc.runPaymentReconcileLoop(store, v0) })
	run(func(v0 context.Context) { svc.runDailyPaymentReconciliationLoop(store, v0) })
	wg.Wait()
	return nil
}

func runPaymentNotificationLoop(store *gorm.DB, ctx context.Context) {
	drainPaymentNotifications(store)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			drainPaymentNotifications(store)
		}
	}
}

func (svc Service) runPaymentReconcileLoop(store *gorm.DB, ctx context.Context) {
	svc.reconcileExpiredPaymentOrders(store, ctx)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			svc.reconcileExpiredPaymentOrders(store, ctx)
			if ctx.Err() != nil {
				return
			}
			if _, err := svc.AdminSyncPendingPaymentOrdersContext(ctx, 32); err != nil {
				slog.Warn(fmt.Sprintf("payment pending sync failed: %v", err))
			}
		}
	}
}

func (svc Service) runDailyPaymentReconciliationLoop(store *gorm.DB, ctx context.Context) {
	svc.maybeRunDailyPaymentReconciliation(store, ctx)
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			svc.maybeRunDailyPaymentReconciliation(store, ctx)
		}
	}
}

func drainPaymentNotifications(store *gorm.DB) {
	items, err := paymentrepository.NewStore(store).PendingPaymentNotifications(32)
	if err != nil {
		slog.Warn(fmt.Sprintf("payment notification query failed: %v", err))
		return
	}
	for i := range items {
		item := &items[i]
		if err := processPaymentNotification(store, item); err != nil {
			delay := time.Duration(math.Pow(2, math.Min(float64(item.Attempts), 8))) * 5 * time.Second
			_ = paymentrepository.NewStore(store).RetryPaymentNotification(item.ID, err.Error(), time.Now().Add(delay))
		}
	}
}
