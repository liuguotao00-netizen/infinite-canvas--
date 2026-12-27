package repository

import (
	"errors"
	logsmodel "mfncanvas/internal/modules/logs/model"

	"gorm.io/gorm"
)

type TokenUsage struct {
	InputTokens, OutputTokens, CachedTokens, CacheWriteTokens int64
	Available                                                 bool
}

// LatestUsage 仅读取同一用户、同一账单的成功调用，避免混入其他用户的用量。
func (store *Store) LatestUsage(orderID, userID string) (TokenUsage, error) {
	var log logsmodel.ApiCallLog
	err := store.DB().Select("id", "input_tokens", "output_tokens", "cached_tokens", "cache_write_tokens").Where("billing_order_id = ? AND user_id = ? AND usage_available = ? AND status = ?", orderID, userID, true, "succeeded").Order("created_at desc,id desc").First(&log).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TokenUsage{}, nil
	}
	if err != nil {
		return TokenUsage{}, err
	}
	if log.OutputTokens <= 0 && log.InputTokens <= 0 {
		return TokenUsage{}, nil
	}
	return TokenUsage{InputTokens: log.InputTokens, OutputTokens: log.OutputTokens, CachedTokens: log.CachedTokens, CacheWriteTokens: log.CacheWriteTokens, Available: true}, nil
}
