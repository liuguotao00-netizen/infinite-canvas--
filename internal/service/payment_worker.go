package service

import (
	"context"
	"log"
	"math"
	"time"

	"mfncanvas/internal/repository"
)

// StartPaymentWorker 消费支付通知、过期关单、待支付补查与 T+1 日账单对账。
func StartPaymentWorker() {
	go func() {
		drainPaymentNotifications()
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			drainPaymentNotifications()
		}
	}()
	go func() {
		ctx := context.Background()
		reconcileExpiredPaymentOrders(ctx)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			reconcileExpiredPaymentOrders(ctx)
			if _, err := AdminSyncPendingPaymentOrders(32); err != nil {
				log.Printf("payment pending sync failed: %v", err)
			}
		}
	}()
	go func() {
		ctx := context.Background()
		maybeRunDailyPaymentReconciliation(ctx)
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			maybeRunDailyPaymentReconciliation(ctx)
		}
	}()
}

func drainPaymentNotifications() {
	items, err := repository.PendingPaymentNotifications(32)
	if err != nil {
		log.Printf("payment notification query failed: %v", err)
		return
	}
	for i := range items {
		item := &items[i]
		if err := processPaymentNotification(item); err != nil {
			delay := time.Duration(math.Pow(2, math.Min(float64(item.Attempts), 8))) * 5 * time.Second
			_ = repository.RetryPaymentNotification(item.ID, err.Error(), time.Now().Add(delay))
		}
	}
}
