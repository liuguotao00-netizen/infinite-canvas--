package channels

import (
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	adminModelHealthRecentLimit = 10
	adminModelHealthCacheTTL    = 30 * time.Second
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

type healthKey struct {
	channelID string
	modelKey  string
}

// Health 封装渠道模型健康度短时缓存。
type Health struct {
	mu    sync.Mutex
	cache *AdminChannelModelHealthReport
}

type Sample struct {
	ChannelID, Model, Error, ErrorCode string
	CreatedAt                          time.Time
	Succeeded                          bool
	DurationMs                         int64
}

func (h *Health) Report(now time.Time, load func(time.Time, time.Time) ([]Sample, bool, error)) (*AdminChannelModelHealthReport, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cache != nil && now.Sub(h.cache.ComputedAt) < adminModelHealthCacheTTL {
		return h.cache, nil
	}
	samples, truncated, err := load(now.Add(-7*24*time.Hour), now)
	if err != nil {
		return nil, err
	}
	h.cache = buildAdminChannelModelHealth(samples, now)
	h.cache.Truncated = truncated
	return h.cache, nil
}
func buildAdminChannelModelHealth(logs []Sample, now time.Time) *AdminChannelModelHealthReport {
	type accumulator struct {
		item      AdminChannelModelHealth
		success7d int
		durations []int64
	}
	items := map[healthKey]*accumulator{}
	dayAgo := now.Add(-24 * time.Hour)
	for _, logItem := range logs {
		key := healthKey{channelID: logItem.ChannelID, modelKey: logItem.Model}
		acc := items[key]
		if acc == nil {
			acc = &accumulator{item: AdminChannelModelHealth{ChannelID: logItem.ChannelID, ModelKey: logItem.Model, RecentResults: []bool{}}}
			items[key] = acc
		}
		succeeded := logItem.Succeeded
		acc.item.Requests7d++
		if succeeded {
			acc.success7d++
		}
		calledAt := logItem.CreatedAt
		if calledAt.IsZero() {
			calledAt = parseAPICallLogTime(logItem.CreatedAt.Format(time.RFC3339))
		}
		if acc.item.LastCalledAt == nil && !calledAt.IsZero() {
			t := calledAt.UTC()
			acc.item.LastCalledAt = &t
		}
		if len(acc.item.RecentResults) < adminModelHealthRecentLimit {
			acc.item.RecentResults = append(acc.item.RecentResults, succeeded)
		}
		if !succeeded && acc.item.LastFailedAt == nil {
			if !calledAt.IsZero() {
				t := calledAt.UTC()
				acc.item.LastFailedAt = &t
			}
			acc.item.LastError = strings.TrimSpace(logItem.Error)
			acc.item.LastErrorCode = strings.TrimSpace(logItem.ErrorCode)
		}
		if calledAt.IsZero() || calledAt.Before(dayAgo) {
			continue
		}
		acc.item.Requests24h++
		acc.durations = append(acc.durations, logItem.DurationMs)
		if succeeded {
			acc.item.Succeeded24h++
		} else {
			acc.item.Failed24h++
		}
	}
	report := &AdminChannelModelHealthReport{Items: make([]AdminChannelModelHealth, 0, len(items)), ComputedAt: now}
	for _, acc := range items {
		for left, right := 0, len(acc.item.RecentResults)-1; left < right; left, right = left+1, right-1 {
			acc.item.RecentResults[left], acc.item.RecentResults[right] = acc.item.RecentResults[right], acc.item.RecentResults[left]
		}
		acc.item.SuccessRate24h = optionalFraction(acc.item.Succeeded24h, acc.item.Requests24h)
		acc.item.SuccessRate7d = optionalFraction(acc.success7d, acc.item.Requests7d)
		acc.item.P95DurationMs24h = percentile(acc.durations, 0.95)
		report.Items = append(report.Items, acc.item)
	}
	sort.Slice(report.Items, func(i, j int) bool {
		if report.Items[i].ChannelID == report.Items[j].ChannelID {
			return report.Items[i].ModelKey < report.Items[j].ModelKey
		}
		return report.Items[i].ChannelID < report.Items[j].ChannelID
	})
	return report
}

func optionalFraction(value int, total int) *float64 {
	if total == 0 {
		return nil
	}
	rate := float64(value) / float64(total)
	return &rate
}

func percentile(values []int64, p float64) int64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]int64(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	if p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[len(sorted)-1]
	}
	index := int(float64(len(sorted)-1) * p)
	return sorted[index]
}

func parseAPICallLogTime(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t
		}
	}
	return time.Time{}
}
