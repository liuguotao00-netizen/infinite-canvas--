package repository

import (
	"errors"
	"strings"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

// billingUsageFromAPICallLog 读取同账单最新、带真实 Token 用量的成功调用（异步轮询场景）。
func billingUsageFromAPICallLog(orderID string) (billingTokenUsage, error) {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return billingTokenUsage{}, ErrBillingUsageUnavailable
	}
	db, err := DB()
	if err != nil {
		return billingTokenUsage{}, err
	}
	var log model.ApiCallLog
	err = db.Where(
		"billing_order_id = ? AND usage_available = ? AND status = ?",
		orderID, true, model.ApiCallStatusSucceeded,
	).Order("created_at desc").First(&log).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return billingTokenUsage{}, ErrBillingUsageUnavailable
	}
	if err != nil {
		return billingTokenUsage{}, err
	}
	if log.OutputTokens <= 0 && log.InputTokens <= 0 {
		return billingTokenUsage{}, ErrBillingUsageUnavailable
	}
	return billingTokenUsage{
		InputTokens: log.InputTokens, OutputTokens: log.OutputTokens,
		CachedTokens: log.CachedTokens, CacheWriteTokens: log.CacheWriteTokens,
		Available: true,
	}, nil
}
