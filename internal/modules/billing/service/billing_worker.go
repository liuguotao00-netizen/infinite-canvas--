package service

import (
	billingrepository "mfncanvas/internal/modules/billing/repository"
	"sync"
	"time"
)

const (
	BillingAutoRefundInterval = time.Minute
	BillingAutoRefundBatch    = 100
)

// autoRefundState 是单个 Refunds 实例私有的自动退款扫描状态（游标+失败退避）。
// 状态随 Refunds 实例构造与销毁，不再使用包级可变单例，保证多实例/测试之间完全隔离。
type autoRefundState struct {
	mu       sync.Mutex
	cursor   *billingrepository.BillingAutoRefundCursor
	failures map[string]billingAutoRefundFailure
}

func newAutoRefundState() *autoRefundState {
	return &autoRefundState{failures: map[string]billingAutoRefundFailure{}}
}

type billingAutoRefundFailure struct {
	delay   time.Duration
	RetryAt time.Time
}

func RecordBillingAutoRefundFailure(id string, now time.Time, failures map[string]billingAutoRefundFailure) map[string]billingAutoRefundFailure {
	if failures == nil {
		failures = make(map[string]billingAutoRefundFailure)
	}
	previous := failures[id]
	if _, exists := failures[id]; !exists && len(failures) >= BillingAutoRefundBatch*10 {
		var oldestID string
		var oldest time.Time
		for key, failure := range failures {
			if oldestID == "" || failure.RetryAt.Before(oldest) {
				oldestID, oldest = key, failure.RetryAt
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
	failures[id] = billingAutoRefundFailure{delay: delay, RetryAt: now.Add(delay)}
	return failures
}
