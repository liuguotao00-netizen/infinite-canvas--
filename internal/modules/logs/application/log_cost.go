package application

import (
	"strings"

	"gorm.io/gorm"

	logsdto "mfncanvas/internal/modules/logs/dto"
	kernel "mfncanvas/internal/platform/kernel"
)

func estimateAPICallCost(store *gorm.DB, log *logsdto.ApiCallLog, loadTiers func(store *gorm.DB, channelID, modelKey string) ([]PriceTier, error)) {
	if log == nil || loadTiers == nil {
		return
	}
	if !log.Billable && !log.UsageAvailable {
		return
	}
	if log.Status == logsdto.ApiCallStatusFailed && !log.UsageAvailable {
		return
	}
	channelID := strings.TrimSpace(log.ChannelID)
	modelKey := strings.TrimSpace(log.Model)
	if channelID == "" || modelKey == "" {
		return
	}
	tiers, err := loadTiers(store, channelID, modelKey)
	if err != nil || len(tiers) == 0 {
		return
	}
	tier := tiers[0]
	for _, candidate := range tiers {
		if candidate.Enabled && candidate.PriceConfigured {
			tier = candidate
			break
		}
	}
	if !tier.Enabled || !tier.PriceConfigured {
		return
	}
	var cost int64
	if log.Billable {
		cost = tier.UnitPriceMicrocredits
	}
	if log.UsageAvailable {
		cost += log.InputTokens * tier.InputTokenPriceMicrocredits / 1_000_000
		cost += log.OutputTokens * tier.OutputTokenPriceMicrocredits / 1_000_000
		cost += log.CachedTokens * tier.CachedTokenPriceMicrocredits / 1_000_000
		cost += log.CacheWriteTokens * tier.CacheWriteTokenPriceMicrocredits / 1_000_000
	}
	log.EstimatedCostMicros = cost
	log.CostAvailable = true
	log.Currency = kernel.FirstNonBlankRaw(strings.TrimSpace(tier.Currency), "credits")
}
