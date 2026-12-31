package repository

import (
	"context"
	"strings"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
)

// escapeLikePattern 转义 LIKE 通配符与转义符，避免模型筛选输入 %/_/\ 引发通配失真。
func escapeLikePattern(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
}

// validPerformanceTimezone 校验并返回合法的 IANA 时区名（供 PG AT TIME ZONE 参数化传入），空或非法回退 "UTC"。
func validPerformanceTimezone(raw string) string {
	tz := strings.TrimSpace(raw)
	if tz == "" {
		return "UTC"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil || loc == nil {
		return "UTC"
	}
	return loc.String()
}

// QuerySettledCreditsForPerformance 纯单表扫描 billing_orders（WHERE status = 'settled'）：
// 按最终实际成交的 (channel_id, model_key, capability) 与时间桶统计 actual_amount_microcredits，
// 供顶层 analytics 与 logs 性能聚合结果合并，根治无感切线导致同一账单被多次重试日志重复累加或错归失败渠道的问题。
func (store *Store) QuerySettledCreditsForPerformance(ctx context.Context, filter billingdto.ModelPerformanceCreditsFilter) (*billingdto.ModelPerformanceCreditsAggregate, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	result := &billingdto.ModelPerformanceCreditsAggregate{
		ByBucketEpoch: map[int64]int64{},
		Rows:          []billingdto.ModelPerformanceCreditsRow{},
	}
	if !filter.To.After(filter.From) {
		return result, nil
	}
	bucketSec := filter.BucketSeconds
	if bucketSec <= 0 {
		bucketSec = 3600
	}

	fromText := filter.From.UTC().Format(time.RFC3339)
	toText := filter.To.UTC().Format(time.RFC3339)
	whereParts := []string{
		"status = ?",
		"((settled_at <> '' AND settled_at >= ? AND settled_at < ?) OR (settled_at = '' AND created_at >= ? AND created_at < ?))",
		"model_key <> ''",
	}
	args := []any{
		billingdto.BillingStatusSettled,
		fromText, toText, fromText, toText,
	}
	if capVal := strings.TrimSpace(strings.ToLower(filter.Capability)); capVal != "" && capVal != "all" {
		whereParts = append(whereParts, "LOWER(capability) = ?")
		args = append(args, capVal)
	}
	if chID := strings.TrimSpace(filter.ChannelID); chID != "" {
		whereParts = append(whereParts, "channel_id = ?")
		args = append(args, chID)
	}
	if modelKey := strings.TrimSpace(filter.Model); modelKey != "" {
		whereParts = append(whereParts, `LOWER(model_key) LIKE ? ESCAPE '\'`)
		args = append(args, "%"+escapeLikePattern(strings.ToLower(modelKey))+"%")
	}
	whereSQL := strings.Join(whereParts, " AND ")
	db := store.DB().WithContext(ctx)

	// 1. 按时间桶汇总已结算算力（同步产出窗口总计；按天分桶按合法 IANA 时区对齐本地自然日）
	type bucketCreditRow struct {
		BucketEpoch                int64 `gorm:"column:bucket_epoch"`
		SettledCreditsMicrocredits int64 `gorm:"column:settled_credits_microcredits"`
	}
	var bucketRows []bucketCreditRow
	bucketExpr := `(FLOOR(EXTRACT(EPOCH FROM COALESCE(NULLIF(settled_at, ''), created_at)::timestamptz) / ?) * ?)::bigint`
	bucketPrefixArgs := []any{bucketSec, bucketSec}
	if bucketSec >= 86400 {
		tzName := validPerformanceTimezone(filter.Timezone)
		bucketExpr = `EXTRACT(EPOCH FROM (DATE_TRUNC('day', COALESCE(NULLIF(settled_at, ''), created_at)::timestamptz AT TIME ZONE ?) AT TIME ZONE ?))::bigint`
		bucketPrefixArgs = []any{tzName, tzName}
	}
	bucketSQL := `
SELECT
	` + bucketExpr + ` AS bucket_epoch,
	COALESCE(SUM(actual_amount_microcredits), 0) AS settled_credits_microcredits
FROM billing_orders
WHERE ` + whereSQL + `
GROUP BY bucket_epoch`
	bucketArgs := append(bucketPrefixArgs, args...)
	if err := db.Raw(bucketSQL, bucketArgs...).Scan(&bucketRows).Error; err != nil {
		return nil, err
	}
	for _, b := range bucketRows {
		if b.SettledCreditsMicrocredits > 0 {
			result.ByBucketEpoch[b.BucketEpoch] += b.SettledCreditsMicrocredits
			result.TotalSettledCreditsMicrocredits += b.SettledCreditsMicrocredits
		}
	}

	// 2. 按 (channel_id, model_key, capability) 聚合最终成交算力
	type groupCreditRow struct {
		ChannelID                  string `gorm:"column:channel_id"`
		Model                      string `gorm:"column:model_key"`
		Capability                 string `gorm:"column:capability"`
		SettledCreditsMicrocredits int64  `gorm:"column:settled_credits_microcredits"`
	}
	var grouped []groupCreditRow
	groupSQL := `
SELECT
	channel_id AS channel_id,
	model_key AS model_key,
	LOWER(COALESCE(capability, '')) AS capability,
	COALESCE(SUM(actual_amount_microcredits), 0) AS settled_credits_microcredits
FROM billing_orders
WHERE ` + whereSQL + `
GROUP BY channel_id, model_key, LOWER(COALESCE(capability, ''))`
	if err := db.Raw(groupSQL, args...).Scan(&grouped).Error; err != nil {
		return nil, err
	}
	result.Rows = make([]billingdto.ModelPerformanceCreditsRow, 0, len(grouped))
	for _, g := range grouped {
		result.Rows = append(result.Rows, billingdto.ModelPerformanceCreditsRow{
			ChannelID:                  g.ChannelID,
			Model:                      g.Model,
			Capability:                 g.Capability,
			SettledCreditsMicrocredits: g.SettledCreditsMicrocredits,
		})
	}
	return result, nil
}
