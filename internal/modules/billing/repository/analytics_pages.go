package repository

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrules "mfncanvas/internal/shared/billingrules"
	"time"

	"gorm.io/gorm"
)

// analyticsSettledBillingOrdersQuery 构造已结算账单筛选查询，时间与过滤条件下推到 SQL。
func (store *Store) analyticsSettledBillingOrdersQuery(filter billingdto.OrderFilter) (*gorm.DB, error) {
	db := store.DB()
	query := db.Model(&billingdto.BillingOrder{}).Where("status = ?", billingdto.BillingStatusSettled)
	if filter.UserID != "" {
		query = query.Where("user_id = ?", filter.UserID)
	}
	if filter.Model != "" {
		query = query.Where("model_key = ?", filter.Model)
	}
	if filter.ChannelID != "" {
		query = query.Where("channel_id = ?", filter.ChannelID)
	}
	if filter.Capability != "" {
		query = query.Where("capability = ?", filter.Capability)
	}
	effectiveAt := "COALESCE(NULLIF(settled_at, ''), created_at)"
	if !filter.From.IsZero() {
		query = query.Where(effectiveAt+" >= ?", filter.From.UTC().Format(time.RFC3339))
	}
	if !filter.To.IsZero() {
		query = query.Where(effectiveAt+" < ?", filter.To.UTC().Format(time.RFC3339))
	}
	return query, nil
}

// AnalyticsSettledBillingOrdersPage 按 (created_at,id) keyset 稳定分页读取已结算账单，
// 供总览与财务流式聚合，避免深 OFFSET 与全量扫描。
func (store *Store) AnalyticsSettledBillingOrdersPage(filter billingdto.OrderFilter, afterCreatedAt, afterID string, limit int) ([]billingdto.OrderMetric, error) {
	if limit <= 0 {
		return nil, nil
	}
	query, err := store.analyticsSettledBillingOrdersQuery(filter)
	if err != nil {
		return nil, err
	}
	if afterID != "" {
		query = query.Where("(created_at > ? OR (created_at = ? AND id > ?))", afterCreatedAt, afterCreatedAt, afterID)
	}
	var orders []billingdto.BillingOrder
	err = query.Select("id", "status", "model_key", "capability", "settled_at", "created_at", "actual_amount_microcredits", "cost_billing_mode", "cost_quantity", "cost_configured", "cost_unit_price_microcredits", "cost_output_token_price_microcredits", "quantity").
		Order("created_at asc, id asc").Limit(limit).Find(&orders).Error
	items := make([]billingdto.OrderMetric, 0, len(orders))
	for _, o := range orders {
		items = append(items, billingdto.OrderMetric{ID: o.ID, Status: string(o.Status), ModelKey: o.ModelKey, Capability: o.Capability, SettledAt: o.SettledAt, CreatedAt: o.CreatedAt, ActualAmountMicrocredits: o.ActualAmountMicrocredits, CostConfigured: o.CostPricing.Configured, CostMicrocredits: billingrules.OrderCostMicrocredits(o.CostPricing.Configured, o.CostBillingMode, o.CostPricing.UnitPriceMicrocredits, o.CostPricing.OutputTokenPriceMicrocredits, o.CostQuantity, o.Quantity)})
	}
	return items, err
}
