package channels

import (
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	adminModelHealthCacheTTL         = 30 * time.Second
	publicAvailabilityMinimumSamples = 10
	publicAvailabilityStateReady     = "ready"
	publicAvailabilityStateInsuff    = "insufficient"
	publicAvailabilityStateNoData    = "no_data"
)

type AdminChannelModelHealth struct {
	ChannelID        string     `json:"channelId"`
	ModelKey         string     `json:"modelKey"`
	Requests24h      int        `json:"requests24h"`
	Succeeded24h     int        `json:"succeeded24h"`
	Failed24h        int        `json:"failed24h"`
	SuccessRate24h   *float64   `json:"successRate24h"`
	Requests7d       int        `json:"requests7d"`
	SuccessRate7d    *float64   `json:"successRate7d"`
	P95DurationMs24h int64      `json:"p95DurationMs24h"`
	RecentResults    []bool     `json:"recentResults"`
	LastError        string     `json:"lastError,omitempty"`
	LastErrorCode    string     `json:"lastErrorCode,omitempty"`
	LastFailedAt     *time.Time `json:"lastFailedAt,omitempty"`
	LastCalledAt     *time.Time `json:"lastCalledAt,omitempty"`
}

type AdminChannelModelHealthReport struct {
	Items      []AdminChannelModelHealth `json:"items"`
	ComputedAt time.Time                 `json:"computedAt"`
	Truncated  bool                      `json:"truncated"`
}

// PublicAvailabilityDay 是前台模型目录 7 日按天可用率趋势的单个桶。
type PublicAvailabilityDay struct {
	Day         string
	Rate        *float64
	SampleCount int
	DataState   string
}

// PublicAvailabilityEntry 是单个 (channelID, modelKey) 的前台 24h 可用率与近 10 次点条快照。
type PublicAvailabilityEntry struct {
	Rate24h        *float64
	SampleCount24h int
	Trend7d        []PublicAvailabilityDay
	RecentResults  []bool
	DataState      string
	ComputedAt     time.Time
	DataThrough    *time.Time
}

// PublicAvailabilitySnapshot 是挂在 Health 实例上的 30s TTL 前台可用率只读缓存快照。
type PublicAvailabilitySnapshot struct {
	Items      map[string]PublicAvailabilityEntry
	ComputedAt time.Time
}

func publicAvailabilityMapKey(channelID, modelKey string) string {
	return channelID + "\x00" + modelKey
}

// Health 封装渠道模型健康度短时缓存（管理端详细报告 + 前台 24h 可用率快照）：
// 热路径使用 atomic.Pointer 无锁读，刷新使用 singleflight 去重，严格挂在结构体实例上，无包级可变缓存。
type Health struct {
	cache       atomic.Pointer[AdminChannelModelHealthReport]
	group       singleflight.Group
	publicCache atomic.Pointer[PublicAvailabilitySnapshot]
	publicGroup singleflight.Group
}

// HealthAggregate 是由日志仓储 SQL 聚合产出的单模型健康度汇总（无 50,000 行全局截断）。
type HealthAggregate struct {
	ChannelID        string
	Model            string
	Requests24h      int
	Succeeded24h     int
	Failed24h        int
	Requests7d       int
	Succeeded7d      int
	P95DurationMs24h int64
	RecentResults    []bool
	LastError        string
	LastErrorCode    string
	LastFailedAt     *time.Time
	LastCalledAt     *time.Time
}

// DailyAggregate 是由日志仓储按 UTC 天 SQL 聚合产出的单模型 7 日趋势桶。
type DailyAggregate struct {
	ChannelID string
	Model     string
	Day       string
	Total     int
	Succeeded int
	LatestAt  time.Time
}

// ReportFromAggregates 使用 SQL 聚合结果构建 30s TTL 缓存的管理端健康度报告（永不截断，Truncated=false）。
func (h *Health) ReportFromAggregates(now time.Time, load func(time.Time, time.Time) ([]HealthAggregate, error)) (*AdminChannelModelHealthReport, error) {
	now = now.UTC()
	if cached := h.cache.Load(); cached != nil && now.Sub(cached.ComputedAt) < adminModelHealthCacheTTL {
		return cached, nil
	}
	result, err, _ := h.group.Do("report-agg", func() (any, error) {
		if cached := h.cache.Load(); cached != nil && now.Sub(cached.ComputedAt) < adminModelHealthCacheTTL {
			return cached, nil
		}
		aggs, err := load(now.Add(-7*24*time.Hour), now)
		if err != nil {
			return nil, err
		}
		report := buildAdminChannelModelHealthFromAggregates(aggs, now)
		h.cache.Store(report)
		return report, nil
	})
	if err != nil {
		return nil, err
	}
	return result.(*AdminChannelModelHealthReport), nil
}

// PublicReportFromAggregates 使用 SQL 聚合与按日趋势桶构建 30s TTL 缓存的前台可用率快照。
func (h *Health) PublicReportFromAggregates(now time.Time, load func(time.Time, time.Time) ([]HealthAggregate, []DailyAggregate, error)) (*PublicAvailabilitySnapshot, error) {
	now = now.UTC()
	if cached := h.publicCache.Load(); cached != nil && now.Sub(cached.ComputedAt) < adminModelHealthCacheTTL {
		return cached, nil
	}
	result, err, _ := h.publicGroup.Do("public-report-agg", func() (any, error) {
		if cached := h.publicCache.Load(); cached != nil && now.Sub(cached.ComputedAt) < adminModelHealthCacheTTL {
			return cached, nil
		}
		dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		trendFrom := dayStart.AddDate(0, 0, -6)
		aggs, daily, err := load(trendFrom, now)
		if err != nil {
			return nil, err
		}
		snapshot := buildPublicAvailabilitySnapshotFromAggregates(aggs, daily, trendFrom, now)
		h.publicCache.Store(snapshot)
		return snapshot, nil
	})
	if err != nil {
		return nil, err
	}
	return result.(*PublicAvailabilitySnapshot), nil
}

func buildAdminChannelModelHealthFromAggregates(aggs []HealthAggregate, now time.Time) *AdminChannelModelHealthReport {
	items := make([]AdminChannelModelHealth, 0, len(aggs))
	for _, agg := range aggs {
		recent := append([]bool(nil), agg.RecentResults...)
		if recent == nil {
			recent = []bool{}
		}
		items = append(items, AdminChannelModelHealth{
			ChannelID:        agg.ChannelID,
			ModelKey:         agg.Model,
			Requests24h:      agg.Requests24h,
			Succeeded24h:     agg.Succeeded24h,
			Failed24h:        agg.Failed24h,
			SuccessRate24h:   optionalFraction(agg.Succeeded24h, agg.Requests24h),
			Requests7d:       agg.Requests7d,
			SuccessRate7d:    optionalFraction(agg.Succeeded7d, agg.Requests7d),
			P95DurationMs24h: agg.P95DurationMs24h,
			RecentResults:    recent,
			LastError:        strings.TrimSpace(agg.LastError),
			LastErrorCode:    strings.TrimSpace(agg.LastErrorCode),
			LastFailedAt:     agg.LastFailedAt,
			LastCalledAt:     agg.LastCalledAt,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ChannelID == items[j].ChannelID {
			return items[i].ModelKey < items[j].ModelKey
		}
		return items[i].ChannelID < items[j].ChannelID
	})
	return &AdminChannelModelHealthReport{
		Items:      items,
		ComputedAt: now,
		Truncated:  false,
	}
}

func buildPublicAvailabilitySnapshotFromAggregates(aggs []HealthAggregate, daily []DailyAggregate, trendFrom, now time.Time) *PublicAvailabilitySnapshot {
	dailyByKey := make(map[string]map[string]DailyAggregate)
	for _, d := range daily {
		key := publicAvailabilityMapKey(d.ChannelID, d.Model)
		if dailyByKey[key] == nil {
			dailyByKey[key] = make(map[string]DailyAggregate, 7)
		}
		dailyByKey[key][d.Day] = d
	}
	items := make(map[string]PublicAvailabilityEntry, len(aggs))
	for _, agg := range aggs {
		if strings.TrimSpace(agg.ChannelID) == "" || strings.TrimSpace(agg.Model) == "" {
			continue
		}
		key := publicAvailabilityMapKey(agg.ChannelID, agg.Model)
		recent := append([]bool(nil), agg.RecentResults...)
		if recent == nil {
			recent = []bool{}
		}
		entry := PublicAvailabilityEntry{
			SampleCount24h: agg.Requests24h,
			Trend7d:        make([]PublicAvailabilityDay, 0, 7),
			RecentResults:  recent,
			DataState:      publicAvailabilityDataState(agg.Requests24h),
			ComputedAt:     now,
			DataThrough:    agg.LastCalledAt,
		}
		if agg.Requests24h >= publicAvailabilityMinimumSamples {
			entry.Rate24h = optionalFraction(agg.Succeeded24h, agg.Requests24h)
		}
		dayMap := dailyByKey[key]
		for i := 0; i < 7; i++ {
			dayStr := trendFrom.Add(time.Duration(i) * 24 * time.Hour).UTC().Format("2006-01-02")
			b := dayMap[dayStr]
			day := PublicAvailabilityDay{
				Day:         dayStr,
				SampleCount: b.Total,
				DataState:   publicAvailabilityDataState(b.Total),
			}
			if b.Total >= publicAvailabilityMinimumSamples {
				day.Rate = optionalFraction(b.Succeeded, b.Total)
			}
			if !b.LatestAt.IsZero() && (entry.DataThrough == nil || b.LatestAt.After(*entry.DataThrough)) {
				latest := b.LatestAt.UTC()
				entry.DataThrough = &latest
			}
			entry.Trend7d = append(entry.Trend7d, day)
		}
		items[key] = entry
	}
	return &PublicAvailabilitySnapshot{Items: items, ComputedAt: now}
}

// Lookup 从快照中查询指定 (channelID, modelKey) 的前台可用率；缺失样本时返回标准 no_data 占位对象。
func (s *PublicAvailabilitySnapshot) Lookup(channelID, modelKey string, now time.Time) PublicAvailabilityEntry {
	if s != nil {
		if entry, ok := s.Items[publicAvailabilityMapKey(channelID, modelKey)]; ok {
			return entry
		}
	}
	now = now.UTC()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	trendFrom := dayStart.AddDate(0, 0, -6)
	trend := make([]PublicAvailabilityDay, 0, 7)
	for i := 0; i < 7; i++ {
		trend = append(trend, PublicAvailabilityDay{
			Day:         trendFrom.Add(time.Duration(i) * 24 * time.Hour).UTC().Format("2006-01-02"),
			SampleCount: 0,
			DataState:   publicAvailabilityStateNoData,
		})
	}
	return PublicAvailabilityEntry{
		Trend7d:       trend,
		RecentResults: []bool{},
		DataState:     publicAvailabilityStateNoData,
		ComputedAt:    now,
	}
}

func publicAvailabilityDataState(samples int) string {
	switch {
	case samples <= 0:
		return publicAvailabilityStateNoData
	case samples < publicAvailabilityMinimumSamples:
		return publicAvailabilityStateInsuff
	default:
		return publicAvailabilityStateReady
	}
}

func optionalFraction(value int, total int) *float64 {
	if total == 0 {
		return nil
	}
	rate := float64(value) / float64(total)
	return &rate
}
