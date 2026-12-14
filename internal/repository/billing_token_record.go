package repository

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

type BillingTokenUsageRecord struct {
	InputTokens      int64
	OutputTokens     int64
	CachedTokens     int64
	CacheWriteTokens int64
	Available        bool
	Source           string
}

// RecordBillingTokenUsage 在结算前锁定账单并固化 Token 用量。
func RecordBillingTokenUsage(orderID string, usage BillingTokenUsageRecord) error {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return errors.New("账单 ID 不能为空")
	}
	if !usage.Available {
		return ErrBillingUsageUnavailable
	}
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		order, err := LockBillingOrder(tx, orderID)
		if err != nil {
			return err
		}
		if order.BillingMode != model.BillingModeToken {
			return nil
		}
		if order.UsageAvailable && order.OutputTokens > 0 && usage.Source == billingUsageSourceProvider {
			if order.OutputTokens != usage.OutputTokens || order.InputTokens != usage.InputTokens {
				return errors.New("Token 用量与已记录用量不一致，需人工核对")
			}
			return nil
		}
		if order.Status != model.BillingStatusReserved && order.Status != model.BillingStatusRunning && order.Status != model.BillingStatusUncertain {
			return errors.New("当前订单状态不允许记录 Token 用量")
		}
		source := strings.TrimSpace(usage.Source)
		if source == "" {
			source = billingUsageSourceProvider
		}
		return updateBillingOrderState(tx, order, map[string]any{
			"input_tokens":       usage.InputTokens,
			"output_tokens":      usage.OutputTokens,
			"cached_tokens":      usage.CachedTokens,
			"cache_write_tokens": usage.CacheWriteTokens,
			"usage_available":    usage.Available,
			"usage_source":       source,
			"updated_at":         time.Now().UTC().Format(time.RFC3339),
		})
	})
}