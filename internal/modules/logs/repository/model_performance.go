package repository

import (
	"context"
	"math"
	"strings"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
)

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

// QueryModelPerformanceAggregates 纯单表查询 api_call_logs（create 根请求），绝不跨模块 JOIN billing_orders：
// 一次返回汇总指标、时间桶序列、全量按币种估算成本与 (channel_id, model, capability) 性能明细；
// 已结算算力由顶层 analytics 从 billing 模块独立聚合并按维度归并，根治无感切线时算力翻倍统计与错归失败渠道问题。
func (store *Store) QueryModelPerformanceAggregates(ctx context.Context, filter logsdto.ModelPerformanceFilter) (*logsdto.ModelPerformanceRawAggregate, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !filter.To.After(filter.From) {
		return &logsdto.ModelPerformanceRawAggregate{
			Summary: logsdto.ModelPerformanceSummary{EstimatedCostByCurrency: map[string]int64{}},
			Series:  []logsdto.ModelPerformanceBucket{},
			Rows:    []logsdto.ModelPerformanceRow{},
		}, nil
	}
	bucketSec := filter.BucketSeconds
	if bucketSec <= 0 {
		bucketSec = 3600
	}

	whereParts := []string{
		"l.request_kind = ?",
		"l.status IN (?, ?)",
		"l.created_at >= ?",
		"l.created_at < ?",
		"l.model <> ''",
	}
	baseArgs := []any{
		logsdto.ApiCallRequestKindCreate,
		string(logsdto.ApiCallStatusSucceeded),
		string(logsdto.ApiCallStatusFailed),
		filter.From.UTC(),
		filter.To.UTC(),
	}
	if capVal := strings.TrimSpace(strings.ToLower(filter.Capability)); capVal != "" && capVal != "all" {
		whereParts = append(whereParts, "LOWER(l.capability) = ?")
		baseArgs = append(baseArgs, capVal)
	}
	if chID := strings.TrimSpace(filter.ChannelID); chID != "" {
		whereParts = append(whereParts, "l.channel_id = ?")
		baseArgs = append(baseArgs, chID)
	}
	if modelKey := strings.TrimSpace(filter.Model); modelKey != "" {
		whereParts = append(whereParts, `LOWER(l.model) LIKE ? ESCAPE '\'`)
		baseArgs = append(baseArgs, "%"+escapeLikePattern(strings.ToLower(modelKey))+"%")
	}
	whereSQL := strings.Join(whereParts, " AND ")
	db := store.DB().WithContext(ctx)

	// 1. 汇总指标查询（纯单表 api_call_logs）
	type summaryRow struct {
		TotalRequests     int64 `gorm:"column:total_requests"`
		SucceededRequests int64 `gorm:"column:succeeded_requests"`
		FailedRequests    int64 `gorm:"column:failed_requests"`
		AvgDurationMs     int64 `gorm:"column:avg_duration_ms"`
		P95DurationMs     int64 `gorm:"column:p95_duration_ms"`
		AvgFirstTokenMs   int64 `gorm:"column:avg_first_token_ms"`
		P95FirstTokenMs   int64 `gorm:"column:p95_first_token_ms"`
		TTFTSampleCount   int64 `gorm:"column:ttft_sample_count"`
		GenOutputTokens   int64 `gorm:"column:gen_output_tokens"`
		GenDurationMs     int64 `gorm:"column:gen_duration_ms"`
		InputTokens       int64 `gorm:"column:input_tokens"`
		OutputTokens      int64 `gorm:"column:output_tokens"`
		CachedTokens      int64 `gorm:"column:cached_tokens"`
		CacheWriteTokens  int64 `gorm:"column:cache_write_tokens"`
		FailoverRequests  int64 `gorm:"column:failover_requests"`
	}
	var sum summaryRow
	summarySQL := `
SELECT
	COUNT(*) AS total_requests,
	COUNT(*) FILTER (WHERE l.status = 'succeeded') AS succeeded_requests,
	COUNT(*) FILTER (WHERE l.status = 'failed') AS failed_requests,
	COALESCE(ROUND(AVG(l.duration_ms))::bigint, 0) AS avg_duration_ms,
	COALESCE((PERCENTILE_DISC(0.95) WITHIN GROUP (ORDER BY l.duration_ms))::bigint, 0) AS p95_duration_ms,
	COALESCE(ROUND(AVG(l.first_token_ms) FILTER (WHERE l.first_token_ms > 0))::bigint, 0) AS avg_first_token_ms,
	COALESCE((PERCENTILE_DISC(0.95) WITHIN GROUP (ORDER BY l.first_token_ms) FILTER (WHERE l.first_token_ms > 0))::bigint, 0) AS p95_first_token_ms,
	COUNT(*) FILTER (WHERE l.first_token_ms > 0) AS ttft_sample_count,
	COALESCE(SUM(l.output_tokens) FILTER (WHERE l.status = 'succeeded' AND l.output_tokens > 0 AND l.duration_ms > l.first_token_ms), 0) AS gen_output_tokens,
	COALESCE(SUM(GREATEST(l.duration_ms - l.first_token_ms, 1)) FILTER (WHERE l.status = 'succeeded' AND l.output_tokens > 0 AND l.duration_ms > l.first_token_ms), 0) AS gen_duration_ms,
	COALESCE(SUM(l.input_tokens), 0) AS input_tokens,
	COALESCE(SUM(l.output_tokens), 0) AS output_tokens,
	COALESCE(SUM(l.cached_tokens), 0) AS cached_tokens,
	COALESCE(SUM(l.cache_write_tokens), 0) AS cache_write_tokens,
	COUNT(*) FILTER (WHERE l.route_run > 1) AS failover_requests
FROM api_call_logs l
WHERE ` + whereSQL
	if err := db.Raw(summarySQL, baseArgs...).Scan(&sum).Error; err != nil {
		return nil, err
	}

	// 2. 独立全量按币种汇总估算成本（不带 LIMIT 200，彻底消除超 200 组截断与同组多币种 MAX(currency) 混算）
	type currencyCostRow struct {
		Currency            string `gorm:"column:currency"`
		EstimatedCostMicros int64  `gorm:"column:estimated_cost_micros"`
	}
	var currencyCosts []currencyCostRow
	currencyCostSQL := `
SELECT
	UPPER(TRIM(l.currency)) AS currency,
	COALESCE(SUM(l.estimated_cost_micros), 0) AS estimated_cost_micros
FROM api_call_logs l
WHERE ` + whereSQL + ` AND l.cost_available = true AND TRIM(COALESCE(l.currency, '')) <> ''
GROUP BY UPPER(TRIM(l.currency))`
	if err := db.Raw(currencyCostSQL, baseArgs...).Scan(&currencyCosts).Error; err != nil {
		return nil, err
	}
	costByCurrency := make(map[string]int64, len(currencyCosts))
	for _, item := range currencyCosts {
		if item.EstimatedCostMicros > 0 && item.Currency != "" {
			costByCurrency[item.Currency] = item.EstimatedCostMicros
		}
	}

	// 3. 按时间桶聚合趋势（纯单表 api_call_logs；按天分桶按合法 IANA 时区对齐本地自然日）
	type bucketRow struct {
		BucketEpoch      int64 `gorm:"column:bucket_epoch"`
		Requests         int64 `gorm:"column:requests"`
		Succeeded        int64 `gorm:"column:succeeded"`
		Failed           int64 `gorm:"column:failed"`
		AvgDurationMs    int64 `gorm:"column:avg_duration_ms"`
		AvgFirstTokenMs  int64 `gorm:"column:avg_first_token_ms"`
		TTFTSampleCount  int64 `gorm:"column:ttft_sample_count"`
		GenOutputTokens  int64 `gorm:"column:gen_output_tokens"`
		GenDurationMs    int64 `gorm:"column:gen_duration_ms"`
		InputTokens      int64 `gorm:"column:input_tokens"`
		OutputTokens     int64 `gorm:"column:output_tokens"`
		CachedTokens     int64 `gorm:"column:cached_tokens"`
		FailoverRequests int64 `gorm:"column:failover_requests"`
	}
	var bucketRows []bucketRow
	bucketExpr := `(FLOOR(EXTRACT(EPOCH FROM l.created_at) / ?) * ?)::bigint`
	bucketPrefixArgs := []any{bucketSec, bucketSec}
	if bucketSec >= 86400 {
		tzName := validPerformanceTimezone(filter.Timezone)
		bucketExpr = `EXTRACT(EPOCH FROM (DATE_TRUNC('day', l.created_at AT TIME ZONE ?) AT TIME ZONE ?))::bigint`
		bucketPrefixArgs = []any{tzName, tzName}
	}
	bucketSQL := `
SELECT
	` + bucketExpr + ` AS bucket_epoch,
	COUNT(*) AS requests,
	COUNT(*) FILTER (WHERE l.status = 'succeeded') AS succeeded,
	COUNT(*) FILTER (WHERE l.status = 'failed') AS failed,
	COALESCE(ROUND(AVG(l.duration_ms))::bigint, 0) AS avg_duration_ms,
	COALESCE(ROUND(AVG(l.first_token_ms) FILTER (WHERE l.first_token_ms > 0))::bigint, 0) AS avg_first_token_ms,
	COUNT(*) FILTER (WHERE l.first_token_ms > 0) AS ttft_sample_count,
	COALESCE(SUM(l.output_tokens) FILTER (WHERE l.status = 'succeeded' AND l.output_tokens > 0 AND l.duration_ms > l.first_token_ms), 0) AS gen_output_tokens,
	COALESCE(SUM(GREATEST(l.duration_ms - l.first_token_ms, 1)) FILTER (WHERE l.status = 'succeeded' AND l.output_tokens > 0 AND l.duration_ms > l.first_token_ms), 0) AS gen_duration_ms,
	COALESCE(SUM(l.input_tokens), 0) AS input_tokens,
	COALESCE(SUM(l.output_tokens), 0) AS output_tokens,
	COALESCE(SUM(l.cached_tokens), 0) AS cached_tokens,
	COUNT(*) FILTER (WHERE l.route_run > 1) AS failover_requests
FROM api_call_logs l
WHERE ` + whereSQL + `
GROUP BY bucket_epoch
ORDER BY bucket_epoch ASC`
	bucketArgs := append(bucketPrefixArgs, baseArgs...)
	if err := db.Raw(bucketSQL, bucketArgs...).Scan(&bucketRows).Error; err != nil {
		return nil, err
	}

	// 4. 按 (channel_id, model, capability, currency) 分组排行明细（纯单表 api_call_logs），
	// 严格按币种分列展示成本，避免同一渠道/模型切换币种（如 CNY/USD）时被 MAX(currency) 混算。
	type groupRow struct {
		ChannelID           string `gorm:"column:channel_id"`
		Model               string `gorm:"column:model"`
		Capability          string `gorm:"column:capability"`
		Currency            string `gorm:"column:currency"`
		Requests            int64  `gorm:"column:requests"`
		Succeeded           int64  `gorm:"column:succeeded"`
		Failed              int64  `gorm:"column:failed"`
		AvgDurationMs       int64  `gorm:"column:avg_duration_ms"`
		P95DurationMs       int64  `gorm:"column:p95_duration_ms"`
		AvgFirstTokenMs     int64  `gorm:"column:avg_first_token_ms"`
		P95FirstTokenMs     int64  `gorm:"column:p95_first_token_ms"`
		GenOutputTokens     int64  `gorm:"column:gen_output_tokens"`
		GenDurationMs       int64  `gorm:"column:gen_duration_ms"`
		InputTokens         int64  `gorm:"column:input_tokens"`
		OutputTokens        int64  `gorm:"column:output_tokens"`
		CachedTokens        int64  `gorm:"column:cached_tokens"`
		CacheWriteTokens    int64  `gorm:"column:cache_write_tokens"`
		FailoverRequests    int64  `gorm:"column:failover_requests"`
		EstimatedCostMicros int64  `gorm:"column:estimated_cost_micros"`
	}
	var grouped []groupRow
	groupSQL := `
SELECT
	l.channel_id AS channel_id,
	l.model AS model,
	LOWER(COALESCE(l.capability, '')) AS capability,
	UPPER(TRIM(COALESCE(l.currency, ''))) AS currency,
	COUNT(*) AS requests,
	COUNT(*) FILTER (WHERE l.status = 'succeeded') AS succeeded,
	COUNT(*) FILTER (WHERE l.status = 'failed') AS failed,
	COALESCE(ROUND(AVG(l.duration_ms))::bigint, 0) AS avg_duration_ms,
	COALESCE((PERCENTILE_DISC(0.95) WITHIN GROUP (ORDER BY l.duration_ms))::bigint, 0) AS p95_duration_ms,
	COALESCE(ROUND(AVG(l.first_token_ms) FILTER (WHERE l.first_token_ms > 0))::bigint, 0) AS avg_first_token_ms,
	COALESCE((PERCENTILE_DISC(0.95) WITHIN GROUP (ORDER BY l.first_token_ms) FILTER (WHERE l.first_token_ms > 0))::bigint, 0) AS p95_first_token_ms,
	COALESCE(SUM(l.output_tokens) FILTER (WHERE l.status = 'succeeded' AND l.output_tokens > 0 AND l.duration_ms > l.first_token_ms), 0) AS gen_output_tokens,
	COALESCE(SUM(GREATEST(l.duration_ms - l.first_token_ms, 1)) FILTER (WHERE l.status = 'succeeded' AND l.output_tokens > 0 AND l.duration_ms > l.first_token_ms), 0) AS gen_duration_ms,
	COALESCE(SUM(l.input_tokens), 0) AS input_tokens,
	COALESCE(SUM(l.output_tokens), 0) AS output_tokens,
	COALESCE(SUM(l.cached_tokens), 0) AS cached_tokens,
	COALESCE(SUM(l.cache_write_tokens), 0) AS cache_write_tokens,
	COUNT(*) FILTER (WHERE l.route_run > 1) AS failover_requests,
	COALESCE(SUM(CASE WHEN l.cost_available THEN l.estimated_cost_micros ELSE 0 END), 0) AS estimated_cost_micros
FROM api_call_logs l
WHERE ` + whereSQL + `
GROUP BY l.channel_id, l.model, LOWER(COALESCE(l.capability, '')), UPPER(TRIM(COALESCE(l.currency, '')))
ORDER BY requests DESC, l.model ASC, currency ASC
LIMIT 200`
	if err := db.Raw(groupSQL, baseArgs...).Scan(&grouped).Error; err != nil {
		return nil, err
	}

	rows := make([]logsdto.ModelPerformanceRow, 0, len(grouped))
	for _, g := range grouped {
		rows = append(rows, logsdto.ModelPerformanceRow{
			ChannelID:           g.ChannelID,
			Model:               g.Model,
			Capability:          g.Capability,
			Requests:            g.Requests,
			Succeeded:           g.Succeeded,
			Failed:              g.Failed,
			SuccessRate:         perfPercent(g.Succeeded, g.Requests),
			AvgDurationMs:       g.AvgDurationMs,
			P95DurationMs:       g.P95DurationMs,
			AvgFirstTokenMs:     g.AvgFirstTokenMs,
			P95FirstTokenMs:     g.P95FirstTokenMs,
			AvgTokensPerSec:     perfTokensPerSec(g.GenOutputTokens, g.GenDurationMs),
			InputTokens:         g.InputTokens,
			OutputTokens:        g.OutputTokens,
			CachedTokens:        g.CachedTokens,
			CacheWriteTokens:    g.CacheWriteTokens,
			TotalTokens:         g.InputTokens + g.OutputTokens,
			CacheHitRate:        perfPercent(g.CachedTokens, g.InputTokens),
			FailoverRequests:    g.FailoverRequests,
			EstimatedCostMicros: g.EstimatedCostMicros,
			Currency:            g.Currency,
		})
	}

	series := make([]logsdto.ModelPerformanceBucket, 0, len(bucketRows))
	for _, b := range bucketRows {
		series = append(series, logsdto.ModelPerformanceBucket{
			BucketEpoch:      b.BucketEpoch,
			Requests:         b.Requests,
			Succeeded:        b.Succeeded,
			Failed:           b.Failed,
			SuccessRate:      perfPercent(b.Succeeded, b.Requests),
			AvgDurationMs:    b.AvgDurationMs,
			AvgFirstTokenMs:  b.AvgFirstTokenMs,
			AvgTokensPerSec:  perfTokensPerSec(b.GenOutputTokens, b.GenDurationMs),
			InputTokens:      b.InputTokens,
			TotalTokens:      b.InputTokens + b.OutputTokens,
			CachedTokens:     b.CachedTokens,
			CacheHitRate:     perfPercent(b.CachedTokens, b.InputTokens),
			FailoverRequests: b.FailoverRequests,
			TTFTSampleCount:  b.TTFTSampleCount,
			GenOutputTokens:  b.GenOutputTokens,
			GenDurationMs:    b.GenDurationMs,
		})
	}

	return &logsdto.ModelPerformanceRawAggregate{
		Summary: logsdto.ModelPerformanceSummary{
			TotalRequests:           sum.TotalRequests,
			SucceededRequests:       sum.SucceededRequests,
			FailedRequests:          sum.FailedRequests,
			SuccessRate:             perfPercent(sum.SucceededRequests, sum.TotalRequests),
			AvgDurationMs:           sum.AvgDurationMs,
			P95DurationMs:           sum.P95DurationMs,
			AvgFirstTokenMs:         sum.AvgFirstTokenMs,
			P95FirstTokenMs:         sum.P95FirstTokenMs,
			TTFTSampleCount:         sum.TTFTSampleCount,
			AvgTokensPerSec:         perfTokensPerSec(sum.GenOutputTokens, sum.GenDurationMs),
			InputTokens:             sum.InputTokens,
			OutputTokens:            sum.OutputTokens,
			CachedTokens:            sum.CachedTokens,
			CacheWriteTokens:        sum.CacheWriteTokens,
			TotalTokens:             sum.InputTokens + sum.OutputTokens,
			CacheHitRate:            perfPercent(sum.CachedTokens, sum.InputTokens),
			FailoverRequests:        sum.FailoverRequests,
			EstimatedCostByCurrency: costByCurrency,
		},
		Series: series,
		Rows:   rows,
	}, nil
}

func perfPercent(num, den int64) float64 {
	if den <= 0 || num <= 0 {
		return 0
	}
	v := float64(num) * 100.0 / float64(den)
	if v > 100 {
		v = 100
	}
	return math.Round(v*100) / 100
}

func perfTokensPerSec(outputTokens, durationMs int64) float64 {
	if outputTokens <= 0 || durationMs <= 0 {
		return 0
	}
	v := float64(outputTokens) * 1000.0 / float64(durationMs)
	return math.Round(v*100) / 100
}
