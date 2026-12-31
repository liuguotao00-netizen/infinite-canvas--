package service

import (
	"context"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
)

// QuerySettledCreditsForPerformance 暴露 billing 单表已结算算力聚合，供顶层 analytics 性能大盘合并使用。
func QuerySettledCreditsForPerformance(ctx context.Context, store *gorm.DB, filter billingdto.ModelPerformanceCreditsFilter) (*billingdto.ModelPerformanceCreditsAggregate, error) {
	return billingrepository.NewStore(store).QuerySettledCreditsForPerformance(ctx, filter)
}
