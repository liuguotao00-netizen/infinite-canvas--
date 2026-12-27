package repository

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	"time"

	"gorm.io/gorm"
)

// analyticsSettledBillingOrdersQuery 构造已结算账单筛选查询，时间与过滤条件下推到 SQL。
func (store *Store) analyticsSettledBillingOrdersQuery(filter billingdto.OrderFilter) (*gorm.DB, error) {
	db := store.DB()
	query := db.Model(&billingmodel.BillingOrder{}).Where("status = ?", billingdto.BillingStatusSettled)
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
	// 避免对 settled_at/created_at 使用 COALESCE/NULLIF 函数包裹而屏蔽索引；拆分为可直接命中索引的范围条件。
	hasFrom := !filter.From.IsZero()
	hasTo := !filter.To.IsZero()
	fromText := ""
	toText := ""
	if hasFrom {
		fromText = filter.From.UTC().Format(time.RFC3339)
	}
	if hasTo {
		toText = filter.To.UTC().Format(time.RFC3339)
	}
	switch {
	case hasFrom && hasTo:
		query = query.Where(
			"((settled_at <> '' AND settled_at >= ? AND settled_at < ?) OR (settled_at = '' AND created_at >= ? AND created_at < ?))",
			fromText, toText, fromText, toText,
		)
	case hasFrom:
		query = query.Where(
			"((settled_at <> '' AND settled_at >= ?) OR (settled_at = '' AND created_at >= ?))",
			fromText, fromText,
		)
	case hasTo:
		query = query.Where(
			"((settled_at <> '' AND settled_at < ?) OR (settled_at = '' AND created_at < ?))",
			toText, toText,
		)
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
	var orders []billingmodel.BillingOrder
	err = query.Select("id", "status", "model_key", "capability", "settled_at", "created_at", "actual_amount_microcredits", "cost_amount_microcredits", "cost_configured").
		Order("created_at asc, id asc").Limit(limit).Find(&orders).Error
	items := make([]billingdto.OrderMetric, 0, len(orders))
	for _, o := range orders {
		items = append(items, billingdto.OrderMetric{ID: o.ID, Status: string(o.Status), ModelKey: o.ModelKey, Capability: o.Capability, SettledAt: o.SettledAt, CreatedAt: o.CreatedAt, ActualAmountMicrocredits: o.ActualAmountMicrocredits, CostConfigured: o.CostPricing.Configured, CostMicrocredits: o.CostAmountMicrocredits})
	}
	return items, err
}
