package analytics

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	logsdto "mfncanvas/internal/modules/logs/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/kernel"
)

const maxPerformanceRangeDays = 90

// ModelPerformanceQuery 是管理端模型性能监控大盘查询参数。
// 支持快捷窗口（1h / 24h / 7d / 30d）以及与 /admin 运行总览一致的自定义日期区间（from / to，YYYY-MM-DD 或 RFC3339）。
type ModelPerformanceQuery struct {
	Window     string // "1h" / "24h" / "7d" / "30d" / "custom"
	From       string // 可选：YYYY-MM-DD 或 RFC3339
	To         string // 可选：YYYY-MM-DD 或 RFC3339
	Capability string // "" / "all" / "text" / "image" / "video" / "audio"
	ChannelID  string
	Model      string
	TZ         string
}

// AdminModelPerformance 汇总指定时间窗口的模型性能（成功率、耗时、TTFT、tok/s、RPM/TPM）与 Token/算力消耗。
func (a Service) AdminModelPerformance(ctx context.Context, actor usersdto.Actor, query ModelPerformanceQuery) (*logsdto.ModelPerformanceReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	if a.ModelPerformance == nil {
		return nil, kernel.NewAppError(500, "模型性能监控聚合能力未配置")
	}

	loc := analyticsLocation(query.TZ)
	now := time.Now().UTC()
	if a.Now != nil {
		now = a.Now().UTC()
	}
	window, from, to, bucketSec, err := resolvePerformanceTimeRange(query, now, loc)
	if err != nil {
		return nil, err
	}

	filter := logsdto.ModelPerformanceFilter{
		From:          from,
		To:            to,
		BucketSeconds: bucketSec,
		Timezone:      loc.String(),
		Capability:    strings.TrimSpace(strings.ToLower(query.Capability)),
		ChannelID:     strings.TrimSpace(query.ChannelID),
		Model:         strings.TrimSpace(query.Model),
	}
	raw, err := a.ModelPerformance(ctx, filter)
	if err != nil {
		return nil, err
	}
	if raw == nil {
		raw = &logsdto.ModelPerformanceRawAggregate{
			Summary: logsdto.ModelPerformanceSummary{EstimatedCostByCurrency: map[string]int64{}},
		}
	}
	if raw.Summary.EstimatedCostByCurrency == nil {
		raw.Summary.EstimatedCostByCurrency = map[string]int64{}
	}

	// 顶层合并 billing 单表已结算算力：按真实最终成交渠道与模型精确对齐，避免重试日志重复计入。
	if a.ModelPerformanceCredits != nil {
		creditsAgg, creditsErr := a.ModelPerformanceCredits(ctx, billingdto.ModelPerformanceCreditsFilter{
			From:          from,
			To:            to,
			BucketSeconds: bucketSec,
			Timezone:      loc.String(),
			Capability:    filter.Capability,
			ChannelID:     filter.ChannelID,
			Model:         filter.Model,
		})
		if creditsErr != nil {
			return nil, creditsErr
		}
		mergePerformanceCredits(raw, creditsAgg)
	}

	// 计算窗口平均 RPM（每分钟请求数）与 TPM（每分钟总 Token 吞吐量）。
	minutes := to.Sub(from).Minutes()
	if minutes > 0 {
		raw.Summary.RPM = math.Round((float64(raw.Summary.TotalRequests)/minutes)*100) / 100
		raw.Summary.TPM = math.Round((float64(raw.Summary.TotalTokens)/minutes)*100) / 100
	}

	// 批量补全渠道展示名称。
	if a.ChannelNames != nil && len(raw.Rows) > 0 {
		channelIDSet := make(map[string]bool, len(raw.Rows))
		channelIDs := make([]string, 0, len(raw.Rows))
		for _, row := range raw.Rows {
			id := strings.TrimSpace(row.ChannelID)
			if id != "" && !channelIDSet[id] {
				channelIDSet[id] = true
				channelIDs = append(channelIDs, id)
			}
		}
		if len(channelIDs) > 0 {
			if nameMap, nameErr := a.ChannelNames(ctx, channelIDs); nameErr == nil {
				for i := range raw.Rows {
					if name := strings.TrimSpace(nameMap[raw.Rows[i].ChannelID]); name != "" {
						raw.Rows[i].ChannelName = name
					}
				}
			}
		}
	}
	for i := range raw.Rows {
		if strings.TrimSpace(raw.Rows[i].ChannelName) == "" {
			if raw.Rows[i].ChannelID != "" {
				raw.Rows[i].ChannelName = raw.Rows[i].ChannelID
			} else {
				raw.Rows[i].ChannelName = "未知渠道"
			}
		}
	}

	series := fillPerformanceTimeSeries(from, to, bucketSec, loc, raw.Series)
	rows := raw.Rows
	if rows == nil {
		rows = []logsdto.ModelPerformanceRow{}
	}
	return &logsdto.ModelPerformanceReport{
		Window:        window,
		From:          from,
		To:            to,
		BucketSeconds: bucketSec,
		Summary:       raw.Summary,
		Series:        series,
		Rows:          rows,
	}, nil
}

// resolvePerformanceTimeRange 统一解析自定义 from/to 与快捷窗口：
// 显式提供 from/to 时按自定义区间聚合，按跨度自动选择 5m / 1h / 1d 桶并限制最大 90 天防全表扫。
func resolvePerformanceTimeRange(query ModelPerformanceQuery, now time.Time, loc *time.Location) (string, time.Time, time.Time, int64, error) {
	rawFrom := strings.TrimSpace(query.From)
	rawTo := strings.TrimSpace(query.To)
	if rawFrom != "" || rawTo != "" {
		from, fromIsDate, err := parsePerformanceTimeBound(rawFrom, loc, false)
		if err != nil {
			return "", time.Time{}, time.Time{}, 0, kernel.BadRequest("开始日期格式无效")
		}
		to, toIsDate, err := parsePerformanceTimeBound(rawTo, loc, true)
		if err != nil {
			return "", time.Time{}, time.Time{}, 0, kernel.BadRequest("结束日期格式无效")
		}
		if from.IsZero() && !to.IsZero() {
			from = to.Add(-24 * time.Hour)
		}
		if to.IsZero() && !from.IsZero() {
			to = now
		}
		if !to.After(from) {
			return "", time.Time{}, time.Time{}, 0, kernel.BadRequest("结束时间必须晚于开始时间")
		}
		if to.Sub(from) > time.Duration(maxPerformanceRangeDays+1)*24*time.Hour {
			return "", time.Time{}, time.Time{}, 0, kernel.BadRequest("自定义查询跨度不能超过 90 天")
		}
		_ = fromIsDate
		_ = toIsDate
		return "custom", from.UTC(), to.UTC(), chooseBucketSecondsForSpan(to.Sub(from)), nil
	}

	window, duration, bucketSec := normalizePerformanceWindow(query.Window)
	// 快捷窗口 7d / 30d 与运营总览页同源：对齐本地自然日 [today-(N-1) 00:00, tomorrow 00:00)。
	if window == "7d" || window == "30d" {
		days := 7
		if window == "30d" {
			days = 30
		}
		nowLocal := now.In(loc)
		tomorrowLocal := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
		fromLocal := tomorrowLocal.AddDate(0, 0, -days)
		return window, fromLocal.UTC(), tomorrowLocal.UTC(), 86400, nil
	}
	return window, now.Add(-duration), now, bucketSec, nil
}

func parsePerformanceTimeBound(raw string, loc *time.Location, endOfDay bool) (time.Time, bool, error) {
	if raw == "" {
		return time.Time{}, false, nil
	}
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		return parsed, false, nil
	}
	if day, err := time.ParseInLocation("2006-01-02", raw, loc); err == nil {
		if endOfDay {
			return day.AddDate(0, 0, 1), true, nil
		}
		return day, true, nil
	}
	return time.Time{}, false, kernel.BadRequest("日期格式应为 YYYY-MM-DD 或 RFC3339")
}

func chooseBucketSecondsForSpan(span time.Duration) int64 {
	switch {
	case span <= 2*time.Hour:
		return 300 // 5 分钟桶
	case span <= 48*time.Hour:
		return 3600 // 1 小时桶
	default:
		return 86400 // 按天桶
	}
}

func normalizePerformanceWindow(raw string) (window string, duration time.Duration, bucketSec int64) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1h":
		return "1h", time.Hour, 300
	case "7d":
		return "7d", 7 * 24 * time.Hour, 86400
	case "30d":
		return "30d", 30 * 24 * time.Hour, 86400
	default:
		return "24h", 24 * time.Hour, 3600
	}
}

// mergePerformanceCredits 在顶层 analytics 将 billing 单表已结算算力归并到性能汇总、时间桶与明细行。
func mergePerformanceCredits(raw *logsdto.ModelPerformanceRawAggregate, credits *billingdto.ModelPerformanceCreditsAggregate) {
	if raw == nil || credits == nil {
		return
	}
	raw.Summary.SettledCreditsMicrocredits = credits.TotalSettledCreditsMicrocredits
	if len(credits.ByBucketEpoch) > 0 {
		bucketIndex := make(map[int64]int, len(raw.Series))
		for i := range raw.Series {
			bucketIndex[raw.Series[i].BucketEpoch] = i
		}
		for epoch, amount := range credits.ByBucketEpoch {
			if idx, ok := bucketIndex[epoch]; ok {
				raw.Series[idx].SettledCreditsMicrocredits += amount
			} else if amount > 0 {
				bucketIndex[epoch] = len(raw.Series)
				raw.Series = append(raw.Series, logsdto.ModelPerformanceBucket{
					BucketEpoch:                epoch,
					SettledCreditsMicrocredits: amount,
				})
			}
		}
	}
	if len(credits.Rows) > 0 {
		type dimKey struct {
			channelID  string
			model      string
			capability string
		}
		creditMap := make(map[dimKey]int64, len(credits.Rows))
		for _, r := range credits.Rows {
			k := dimKey{
				channelID:  strings.TrimSpace(r.ChannelID),
				model:      strings.TrimSpace(r.Model),
				capability: strings.ToLower(strings.TrimSpace(r.Capability)),
			}
			creditMap[k] += r.SettledCreditsMicrocredits
		}
		matched := make(map[dimKey]bool, len(raw.Rows))
		for i := range raw.Rows {
			k := dimKey{
				channelID:  strings.TrimSpace(raw.Rows[i].ChannelID),
				model:      strings.TrimSpace(raw.Rows[i].Model),
				capability: strings.ToLower(strings.TrimSpace(raw.Rows[i].Capability)),
			}
			// 同一 (channel_id, model, capability) 因多币种（如 CNY/USD）拆分为多条明细行时，
			// 已结算算力仅归属首个命中行，确保全表算力之和严格等于顶部总算力而不翻倍。
			if !matched[k] {
				raw.Rows[i].SettledCreditsMicrocredits = creditMap[k]
				matched[k] = true
			} else {
				raw.Rows[i].SettledCreditsMicrocredits = 0
			}
		}
		// 对未命中日志 Top 200 的已结算账单维度追加聚合行，确保明细表算力之和严格等于顶部总算力。
		var extraRows []logsdto.ModelPerformanceRow
		for k, amount := range creditMap {
			if matched[k] || amount <= 0 {
				continue
			}
			extraRows = append(extraRows, logsdto.ModelPerformanceRow{
				ChannelID:                  k.channelID,
				Model:                      k.model,
				Capability:                 k.capability,
				SettledCreditsMicrocredits: amount,
			})
		}
		sort.Slice(extraRows, func(i, j int) bool {
			if extraRows[i].SettledCreditsMicrocredits != extraRows[j].SettledCreditsMicrocredits {
				return extraRows[i].SettledCreditsMicrocredits > extraRows[j].SettledCreditsMicrocredits
			}
			if extraRows[i].ChannelID != extraRows[j].ChannelID {
				return extraRows[i].ChannelID < extraRows[j].ChannelID
			}
			if extraRows[i].Model != extraRows[j].Model {
				return extraRows[i].Model < extraRows[j].Model
			}
			return extraRows[i].Capability < extraRows[j].Capability
		})
		raw.Rows = append(raw.Rows, extraRows...)
	}
}

func fillPerformanceTimeSeries(from, to time.Time, bucketSec int64, loc *time.Location, raw []logsdto.ModelPerformanceBucket) []logsdto.ModelPerformanceBucket {
	// 按天分桶时按用户时区自然日对齐，并按请求量/样本量加权合并耗时、重算缓存命中率与生成速率。
	if bucketSec >= 86400 {
		type dayAcc struct {
			bucket          logsdto.ModelPerformanceBucket
			durWeightedSum  int64
			durWeight       int64
			ttftWeightedSum int64
			ttftWeight      int64
			tpsWeightedSum  float64
			tpsWeight       int64
		}
		byDay := make(map[string]*dayAcc, len(raw))
		for _, item := range raw {
			dayKey := time.Unix(item.BucketEpoch, 0).In(loc).Format("2006-01-02")
			acc := byDay[dayKey]
			if acc == nil {
				acc = &dayAcc{}
				byDay[dayKey] = acc
			}
			prev := &acc.bucket
			prev.BucketEpoch = item.BucketEpoch
			prev.Requests += item.Requests
			prev.Succeeded += item.Succeeded
			prev.Failed += item.Failed
			prev.InputTokens += item.InputTokens
			prev.TotalTokens += item.TotalTokens
			prev.CachedTokens += item.CachedTokens
			prev.FailoverRequests += item.FailoverRequests
			prev.SettledCreditsMicrocredits += item.SettledCreditsMicrocredits
			prev.TTFTSampleCount += item.TTFTSampleCount
			prev.GenOutputTokens += item.GenOutputTokens
			prev.GenDurationMs += item.GenDurationMs

			if item.AvgDurationMs > 0 {
				weight := item.Requests
				if weight <= 0 {
					weight = 1
				}
				acc.durWeightedSum += item.AvgDurationMs * weight
				acc.durWeight += weight
			}
			if item.AvgFirstTokenMs > 0 {
				weight := item.TTFTSampleCount
				if weight <= 0 {
					weight = item.Requests
				}
				if weight <= 0 {
					weight = 1
				}
				acc.ttftWeightedSum += item.AvgFirstTokenMs * weight
				acc.ttftWeight += weight
			}
			if item.AvgTokensPerSec > 0 && item.GenDurationMs <= 0 {
				weight := item.Succeeded
				if weight <= 0 {
					weight = item.Requests
				}
				if weight <= 0 {
					weight = 1
				}
				acc.tpsWeightedSum += item.AvgTokensPerSec * float64(weight)
				acc.tpsWeight += weight
			}
		}
		startLocal := from.In(loc)
		endLocal := to.Add(-time.Nanosecond).In(loc)
		startDay := time.Date(startLocal.Year(), startLocal.Month(), startLocal.Day(), 0, 0, 0, 0, loc)
		endDay := time.Date(endLocal.Year(), endLocal.Month(), endLocal.Day(), 0, 0, 0, 0, loc)
		series := make([]logsdto.ModelPerformanceBucket, 0, 32)
		for day := startDay; !day.After(endDay); day = day.AddDate(0, 0, 1) {
			dayKey := day.Format("2006-01-02")
			acc, exists := byDay[dayKey]
			if !exists {
				series = append(series, logsdto.ModelPerformanceBucket{
					BucketEpoch: day.Unix(),
					Label:       day.Format("01-02"),
				})
				continue
			}
			item := acc.bucket
			item.BucketEpoch = day.Unix()
			item.Label = day.Format("01-02")
			if item.Requests > 0 {
				item.SuccessRate = math.Round((float64(item.Succeeded)*100.0/float64(item.Requests))*100) / 100
			}
			if acc.durWeight > 0 {
				item.AvgDurationMs = int64(math.Round(float64(acc.durWeightedSum) / float64(acc.durWeight)))
			}
			if acc.ttftWeight > 0 {
				item.AvgFirstTokenMs = int64(math.Round(float64(acc.ttftWeightedSum) / float64(acc.ttftWeight)))
			}
			if item.GenOutputTokens > 0 && item.GenDurationMs > 0 {
				item.AvgTokensPerSec = math.Round((float64(item.GenOutputTokens)*1000.0/float64(item.GenDurationMs))*100) / 100
			} else if acc.tpsWeight > 0 {
				item.AvgTokensPerSec = math.Round((acc.tpsWeightedSum/float64(acc.tpsWeight))*100) / 100
			}
			if item.InputTokens > 0 && item.CachedTokens > 0 {
				rate := float64(item.CachedTokens) * 100.0 / float64(item.InputTokens)
				if rate > 100 {
					rate = 100
				}
				item.CacheHitRate = math.Round(rate*100) / 100
			} else {
				item.CacheHitRate = 0
			}
			series = append(series, item)
		}
		return series
	}

	byEpoch := make(map[int64]logsdto.ModelPerformanceBucket, len(raw))
	for _, item := range raw {
		byEpoch[item.BucketEpoch] = item
	}
	startEpoch := (from.Unix() / bucketSec) * bucketSec
	endEpoch := ((to.Unix() - 1) / bucketSec) * bucketSec
	if endEpoch < startEpoch {
		endEpoch = startEpoch
	}
	series := make([]logsdto.ModelPerformanceBucket, 0, int((endEpoch-startEpoch)/bucketSec)+1)
	for epoch := startEpoch; epoch <= endEpoch; epoch += bucketSec {
		item, exists := byEpoch[epoch]
		if !exists {
			item = logsdto.ModelPerformanceBucket{BucketEpoch: epoch}
		}
		t := time.Unix(epoch, 0).In(loc)
		if to.Sub(from) > 24*time.Hour {
			item.Label = t.Format("01-02 15:00")
		} else {
			item.Label = t.Format("15:04")
		}
		series = append(series, item)
	}
	return series
}
