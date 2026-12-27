package repository

import (
	"strings"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
)

const adminModelHealthRecentLimit = 10

// AdminModelHealthAggregate 是单个 (channel_id, model) 经 PostgreSQL SQL 聚合得到的 24h/7d 健康统计与近 10 次结果。
type AdminModelHealthAggregate struct {
	ChannelID        string
	Model            string
	Requests24h      int
	Succeeded24h     int
	Failed24h        int
	Requests7d       int
	Succeeded7d      int
	P95DurationMs24h int64
	RecentResults    []bool // 时间正序（最右侧为最新一次调用），最多 10 条
	LastError        string
	LastErrorCode    string
	LastFailedAt     *time.Time
	LastCalledAt     *time.Time
}

// AdminModelHealthDailyAggregate 是单个 (channel_id, model, UTC day) 的按天 SQL 聚合统计。
type AdminModelHealthDailyAggregate struct {
	ChannelID string
	Model     string
	Day       string // YYYY-MM-DD (UTC)
	Total     int
	Succeeded int
	LatestAt  time.Time
}

// AdminModelHealthAggregates 通过 PostgreSQL GROUP BY 聚合 24h/7d/P95 指标，
// 并使用窗口函数 ROW_NUMBER() OVER (PARTITION BY channel_id, model ORDER BY created_at DESC) <= 10
// 精准提取每个模型的近 10 次调用结果与最近一次失败详情，彻底消除全局 LIMIT 50000 静默截断。
func (store *Store) AdminModelHealthAggregates(filter logsdto.AdminModelHealthLogFilter, now time.Time) ([]AdminModelHealthAggregate, error) {
	if len(filter.ChannelIDs) == 0 || !filter.To.After(filter.From) {
		return []AdminModelHealthAggregate{}, nil
	}
	db := store.DB()
	dayAgo := now.UTC().Add(-24 * time.Hour)
	statuses := []string{string(logsdto.ApiCallStatusSucceeded), string(logsdto.ApiCallStatusFailed)}

	type statsRow struct {
		ChannelID        string     `gorm:"column:channel_id"`
		Model            string     `gorm:"column:model"`
		Requests24h      int        `gorm:"column:requests_24h"`
		Succeeded24h     int        `gorm:"column:succeeded_24h"`
		Failed24h        int        `gorm:"column:failed_24h"`
		Requests7d       int        `gorm:"column:requests_7d"`
		Succeeded7d      int        `gorm:"column:succeeded_7d"`
		P95DurationMs24h int64      `gorm:"column:p95_duration_ms_24h"`
		LastCalledAt     *time.Time `gorm:"column:last_called_at"`
		LastFailedAt     *time.Time `gorm:"column:last_failed_at"`
	}
	var stats []statsRow
	const statsSQL = `
SELECT
	channel_id,
	model,
	COUNT(*) FILTER (WHERE created_at >= ?) AS requests_24h,
	COUNT(*) FILTER (WHERE created_at >= ? AND status = ?) AS succeeded_24h,
	COUNT(*) FILTER (WHERE created_at >= ? AND status = ?) AS failed_24h,
	COUNT(*) AS requests_7d,
	COUNT(*) FILTER (WHERE status = ?) AS succeeded_7d,
	COALESCE((PERCENTILE_DISC(0.95) WITHIN GROUP (ORDER BY duration_ms) FILTER (WHERE created_at >= ?))::bigint, 0) AS p95_duration_ms_24h,
	MAX(created_at) AS last_called_at,
	MAX(created_at) FILTER (WHERE status = ?) AS last_failed_at
FROM api_call_logs
WHERE channel_id IN ?
  AND model <> ''
  AND request_kind = ?
  AND status IN ?
  AND created_at >= ?
  AND created_at < ?
GROUP BY channel_id, model
ORDER BY channel_id ASC, model ASC
`
	if err := db.Raw(
		statsSQL,
		dayAgo,
		dayAgo, string(logsdto.ApiCallStatusSucceeded),
		dayAgo, string(logsdto.ApiCallStatusFailed),
		string(logsdto.ApiCallStatusSucceeded),
		dayAgo,
		string(logsdto.ApiCallStatusFailed),
		filter.ChannelIDs,
		string(logsdto.ApiCallRequestKindCreate),
		statuses,
		filter.From.UTC(),
		filter.To.UTC(),
	).Scan(&stats).Error; err != nil {
		return nil, err
	}
	if len(stats) == 0 {
		return []AdminModelHealthAggregate{}, nil
	}

	type recentRow struct {
		ChannelID string    `gorm:"column:channel_id"`
		Model     string    `gorm:"column:model"`
		Status    string    `gorm:"column:status"`
		Error     string    `gorm:"column:error"`
		ErrorCode string    `gorm:"column:error_code"`
		CreatedAt time.Time `gorm:"column:created_at"`
		RN        int       `gorm:"column:rn"`
		StatusRN  int       `gorm:"column:status_rn"`
	}
	var recents []recentRow
	const recentSQL = `
WITH ranked AS (
	SELECT
		channel_id,
		model,
		status,
		error,
		error_code,
		created_at,
		ROW_NUMBER() OVER (PARTITION BY channel_id, model ORDER BY created_at DESC, id DESC) AS rn,
		ROW_NUMBER() OVER (PARTITION BY channel_id, model, status ORDER BY created_at DESC, id DESC) AS status_rn
	FROM api_call_logs
	WHERE channel_id IN ?
	  AND model <> ''
	  AND request_kind = ?
	  AND status IN ?
	  AND created_at >= ?
	  AND created_at < ?
)
SELECT channel_id, model, status, error, error_code, created_at, rn, status_rn
FROM ranked
WHERE rn <= ? OR (status = ? AND status_rn = 1)
ORDER BY channel_id ASC, model ASC, rn ASC
`
	if err := db.Raw(
		recentSQL,
		filter.ChannelIDs,
		string(logsdto.ApiCallRequestKindCreate),
		statuses,
		filter.From.UTC(),
		filter.To.UTC(),
		adminModelHealthRecentLimit,
		string(logsdto.ApiCallStatusFailed),
	).Scan(&recents).Error; err != nil {
		return nil, err
	}

	type aggKey struct {
		channelID string
		model     string
	}
	indexByKey := make(map[aggKey]int, len(stats))
	out := make([]AdminModelHealthAggregate, len(stats))
	for i, row := range stats {
		var lastCalled, lastFailed *time.Time
		if row.LastCalledAt != nil && !row.LastCalledAt.IsZero() {
			t := row.LastCalledAt.UTC()
			lastCalled = &t
		}
		if row.LastFailedAt != nil && !row.LastFailedAt.IsZero() {
			t := row.LastFailedAt.UTC()
			lastFailed = &t
		}
		out[i] = AdminModelHealthAggregate{
			ChannelID:        row.ChannelID,
			Model:            row.Model,
			Requests24h:      row.Requests24h,
			Succeeded24h:     row.Succeeded24h,
			Failed24h:        row.Failed24h,
			Requests7d:       row.Requests7d,
			Succeeded7d:      row.Succeeded7d,
			P95DurationMs24h: row.P95DurationMs24h,
			RecentResults:    []bool{},
			LastCalledAt:     lastCalled,
			LastFailedAt:     lastFailed,
		}
		indexByKey[aggKey{channelID: row.ChannelID, model: row.Model}] = i
	}
	for _, row := range recents {
		idx, ok := indexByKey[aggKey{channelID: row.ChannelID, model: row.Model}]
		if !ok {
			continue
		}
		item := &out[idx]
		if row.RN <= adminModelHealthRecentLimit {
			item.RecentResults = append(item.RecentResults, row.Status == string(logsdto.ApiCallStatusSucceeded))
		}
		if row.Status == string(logsdto.ApiCallStatusFailed) && row.StatusRN == 1 {
			item.LastError = strings.TrimSpace(row.Error)
			item.LastErrorCode = strings.TrimSpace(row.ErrorCode)
			if item.LastFailedAt == nil && !row.CreatedAt.IsZero() {
				t := row.CreatedAt.UTC()
				item.LastFailedAt = &t
			}
		}
	}
	// 反转为时间正序（最右侧为最新一次调用），与管理端与前台点条展示一致。
	for i := range out {
		r := out[i].RecentResults
		for left, right := 0, len(r)-1; left < right; left, right = left+1, right-1 {
			r[left], r[right] = r[right], r[left]
		}
	}
	return out, nil
}

// AdminModelHealthDailyAggregates 按 (channel_id, model, UTC 日期) SQL 聚合 7 日可用率趋势桶，零行截断。
func (store *Store) AdminModelHealthDailyAggregates(filter logsdto.AdminModelHealthLogFilter) ([]AdminModelHealthDailyAggregate, error) {
	if len(filter.ChannelIDs) == 0 || !filter.To.After(filter.From) {
		return []AdminModelHealthDailyAggregate{}, nil
	}
	db := store.DB()
	statuses := []string{string(logsdto.ApiCallStatusSucceeded), string(logsdto.ApiCallStatusFailed)}

	type dailyRow struct {
		ChannelID string    `gorm:"column:channel_id"`
		Model     string    `gorm:"column:model"`
		Day       string    `gorm:"column:day_utc"`
		Total     int       `gorm:"column:total"`
		Succeeded int       `gorm:"column:succeeded"`
		LatestAt  time.Time `gorm:"column:latest_at"`
	}
	var rows []dailyRow
	const dailySQL = `
SELECT
	channel_id,
	model,
	TO_CHAR(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS day_utc,
	COUNT(*) AS total,
	COUNT(*) FILTER (WHERE status = ?) AS succeeded,
	MAX(created_at) AS latest_at
FROM api_call_logs
WHERE channel_id IN ?
  AND model <> ''
  AND request_kind = ?
  AND status IN ?
  AND created_at >= ?
  AND created_at < ?
GROUP BY channel_id, model, day_utc
ORDER BY channel_id ASC, model ASC, day_utc ASC
`
	if err := db.Raw(
		dailySQL,
		string(logsdto.ApiCallStatusSucceeded),
		filter.ChannelIDs,
		string(logsdto.ApiCallRequestKindCreate),
		statuses,
		filter.From.UTC(),
		filter.To.UTC(),
	).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]AdminModelHealthDailyAggregate, len(rows))
	for i, row := range rows {
		out[i] = AdminModelHealthDailyAggregate{
			ChannelID: row.ChannelID,
			Model:     row.Model,
			Day:       row.Day,
			Total:     row.Total,
			Succeeded: row.Succeeded,
			LatestAt:  row.LatestAt.UTC(),
		}
	}
	return out, nil
}
