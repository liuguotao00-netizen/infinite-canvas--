package service

import (
	"context"
	"log"
	"sync"
	"time"

	"mfncanvas/internal/repository"
)

const (
	billingAutoRefundInterval = time.Minute
	billingAutoRefundBatch    = 100
)

var billingAutoRefund struct {
	mu       sync.Mutex
	cursor   *repository.BillingAutoRefundCursor
	failures map[string]billingAutoRefundFailure
}

type billingAutoRefundFailure struct {
	delay   time.Duration
	retryAt time.Time
}

// RunBillingAutoRefundNow 开启自动退回后立即扫一轮（与影策一致）。
func RunBillingAutoRefundNow() {
	go autoRefundReviewBilling(context.Background())
}

// StartBillingWorker 账单自动退款（默认关闭，settings billing_auto_refund）。
func StartBillingWorker() {
	go func() {
		ticker := time.NewTicker(billingAutoRefundInterval)
		defer ticker.Stop()
		for {
			autoRefundReviewBilling(context.Background())
			<-ticker.C
		}
	}()
}

func autoRefundReviewBilling(ctx context.Context) int {
	if !billingAutoRefund.mu.TryLock() {
		return 0
	}
	defer billingAutoRefund.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	enabled, err := BillingAutoRefundEnabled()
	if err != nil || !enabled {
		billingAutoRefund.cursor, billingAutoRefund.failures = nil, nil
		return 0
	}

	orders, err := repository.AutoRefundableBillingOrders(billingAutoRefundBatch, billingAutoRefund.cursor)
	if err != nil {
		log.Printf("billing auto-refund query failed: %v", err)
		return 0
	}

	refunded := 0
	now := time.Now()
	for _, order := range orders {
		if ctx.Err() != nil {
			return refunded
		}
		if failure, ok := billingAutoRefund.failures[order.ID]; ok && now.Before(failure.retryAt) {
			billingAutoRefund.cursor = &repository.BillingAutoRefundCursor{CreatedAt: order.CreatedAt, ID: order.ID}
			continue
		}
		changed, err := repository.AutoRefundBillingOrder(order.ID, "")
		if ctx.Err() != nil && err != nil {
			return refunded
		}
		if err != nil {
			billingAutoRefund.failures = recordBillingAutoRefundFailure(order.ID, now, billingAutoRefund.failures)
			log.Printf("billing auto-refund failed: order=%s err=%v", order.ID, err)
		} else {
			delete(billingAutoRefund.failures, order.ID)
			if changed {
				refunded++
			}
		}
		billingAutoRefund.cursor = &repository.BillingAutoRefundCursor{CreatedAt: order.CreatedAt, ID: order.ID}
	}
	if len(orders) < billingAutoRefundBatch {
		billingAutoRefund.cursor = nil
	}
	return refunded
}

func recordBillingAutoRefundFailure(id string, now time.Time, failures map[string]billingAutoRefundFailure) map[string]billingAutoRefundFailure {
	if failures == nil {
		failures = make(map[string]billingAutoRefundFailure)
	}
	previous := failures[id]
	if _, exists := failures[id]; !exists && len(failures) >= billingAutoRefundBatch*10 {
		var oldestID string
		var oldest time.Time
		for key, failure := range failures {
			if oldestID == "" || failure.retryAt.Before(oldest) {
				oldestID, oldest = key, failure.retryAt
			}
		}
		delete(failures, oldestID)
	}
	delay := previous.delay * 2
	if delay < 2*time.Minute {
		delay = 2 * time.Minute
	}
	if delay > time.Hour {
		delay = time.Hour
	}
	failures[id] = billingAutoRefundFailure{delay: delay, retryAt: now.Add(delay)}
	return failures
}
