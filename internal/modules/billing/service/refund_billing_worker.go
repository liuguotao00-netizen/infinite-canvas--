package service

import (
	"context"
	"log/slog"
	"time"

	"gorm.io/gorm"

	billingrepository "mfncanvas/internal/modules/billing/repository"
)

// Refunds 只持有任务筛选和加锁操作。加锁时必须沿用账单仓储传入的事务和用户标识。
type Refunds struct {
	store          *gorm.DB
	failedTaskIDs  func(*gorm.DB, bool) *gorm.DB
	lockRefundTask func(*gorm.DB, string, string) (bool, error)
	scan           chan struct{}
	state          *autoRefundState
}

func NewRefunds(store *gorm.DB, failedTaskIDs func(*gorm.DB, bool) *gorm.DB, lockRefundTask func(*gorm.DB, string, string) (bool, error)) Refunds {
	return Refunds{store: store, failedTaskIDs: failedTaskIDs, lockRefundTask: lockRefundTask, scan: make(chan struct{}, 1), state: newAutoRefundState()}
}

// 合并并发触发，由受生命周期管理的同一 worker 执行即时扫描。
func (svc Refunds) requestScan() {
	select {
	case svc.scan <- struct{}{}:
	default:
	}
}

// RunBillingWorker 运行账单自动退款循环（默认关闭，settings billing_auto_refund）。
// 启动后立即扫描一轮，之后按固定间隔运行；context 取消即退出。
func (svc Refunds) RunBillingWorker(ctx context.Context) error {
	ticker := time.NewTicker(BillingAutoRefundInterval)
	defer ticker.Stop()
	svc.autoRefundReviewBilling(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-svc.scan:
			svc.autoRefundReviewBilling(ctx)
		case <-ticker.C:
			svc.autoRefundReviewBilling(ctx)
		}
	}
}

func (svc Refunds) autoRefundReviewBilling(ctx context.Context) int {
	store := svc.store
	state := svc.state
	if state == nil {
		return 0
	}
	if !state.mu.TryLock() {
		return 0
	}
	defer state.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ctxStore := store.WithContext(ctx)
	repo := billingrepository.NewStore(store).WithContext(ctx)

	enabled, err := BillingAutoRefundEnabled(ctxStore)
	if err != nil || !enabled {
		state.cursor, state.failures = nil, map[string]billingAutoRefundFailure{}
		return 0
	}

	orders, err := repo.AutoRefundableBillingOrders(svc.failedTaskIDs(ctxStore, true), BillingAutoRefundBatch, state.cursor)
	if err != nil {
		slog.Warn("billing auto-refund query failed", "err", err)
		return 0
	}

	refunded := 0
	now := time.Now()
	for _, order := range orders {
		if ctx.Err() != nil {
			return refunded
		}
		if failure, ok := state.failures[order.ID]; ok && now.Before(failure.RetryAt) {
			state.cursor = &billingrepository.BillingAutoRefundCursor{CreatedAt: order.CreatedAt, ID: order.ID}
			continue
		}
		changed, err := repo.AutoRefundBillingOrder(svc.lockRefundTask, order.ID, "")
		if ctx.Err() != nil && err != nil {
			return refunded
		}
		if err != nil {
			state.failures = RecordBillingAutoRefundFailure(order.ID, now, state.failures)
			slog.Warn("billing auto-refund failed", "order", order.ID, "err", err)
		} else {
			delete(state.failures, order.ID)
			if changed {
				refunded++
			}
		}
		state.cursor = &billingrepository.BillingAutoRefundCursor{CreatedAt: order.CreatedAt, ID: order.ID}
	}
	if len(orders) < BillingAutoRefundBatch {
		state.cursor = nil
	}
	return refunded
}
