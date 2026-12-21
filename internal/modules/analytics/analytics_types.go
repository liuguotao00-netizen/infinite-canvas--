package analytics

import "time"

// 运营分析响应 DTO：字段与前端 AdminAnalytics 合同一一对应，金额统一使用 microcredits。
type AnalyticsFinance struct {
	SettledOrders       int      `json:"settledOrders"`
	CostedOrders        int      `json:"costedOrders"`
	RevenueMicrocredits int64    `json:"revenueMicrocredits"`
	CostMicrocredits    int64    `json:"costMicrocredits"`
	ProfitMicrocredits  *int64   `json:"profitMicrocredits"`
	ProfitMargin        *float64 `json:"profitMargin"`
}

type AnalyticsKPI struct {
	ActiveUsers              int              `json:"activeUsers"`
	DAU                      int              `json:"dau"`
	WAU                      int              `json:"wau"`
	MAU                      int              `json:"mau"`
	GenerationTasks          int              `json:"generationTasks"`
	UpstreamRequests         int              `json:"upstreamRequests"`
	SuccessRate              *float64         `json:"successRate"`
	P95DurationMs            int64            `json:"p95DurationMs"`
	CurrentQueuedTasks       int64            `json:"currentQueuedTasks"`
	Finance                  AnalyticsFinance `json:"finance"`
	TotalBalanceMicrocredits int64            `json:"totalBalanceMicrocredits"`
}

type AnalyticsTrendPoint struct {
	Day                  string   `json:"day"`
	Tasks                int      `json:"tasks"`
	Requests             int      `json:"requests"`
	ActiveUsers          int      `json:"activeUsers"`
	RequestSuccessRate   *float64 `json:"requestSuccessRate"`
	ConsumedMicrocredits int64    `json:"consumedMicrocredits"`
}

type AnalyticsModelRow struct {
	Model              string           `json:"model"`
	Capability         string           `json:"capability"`
	Tasks              int              `json:"tasks"`
	Requests           int              `json:"requests"`
	UniqueUsers        int              `json:"uniqueUsers"`
	TaskSuccessRate    *float64         `json:"taskSuccessRate"`
	RequestSuccessRate *float64         `json:"requestSuccessRate"`
	P50DurationMs      int64            `json:"p50DurationMs"`
	P95DurationMs      int64            `json:"p95DurationMs"`
	InputTokens        int64            `json:"inputTokens"`
	OutputTokens       int64            `json:"outputTokens"`
	CachedTokens       int64            `json:"cachedTokens"`
	UsageAvailable     bool             `json:"usageAvailable"`
	MediaCount         int              `json:"mediaCount"`
	VideoSeconds       int              `json:"videoSeconds"`
	Finance            AnalyticsFinance `json:"finance"`
}

type AnalyticsUserRow struct {
	UserID        string `json:"userId"`
	Name          string `json:"name"`
	ActiveDays    int    `json:"activeDays"`
	Tasks         int    `json:"tasks"`
	AgentMessages int    `json:"agentMessages"`
	CanvasDays    int    `json:"canvasDays"`
	Assets        int    `json:"assets"`
	Resources     int    `json:"resources"`
	CommonModel   string `json:"commonModel"`
}

type AnalyticsFailureRow struct {
	Type       string    `json:"type"`
	Model      string    `json:"model"`
	Count      int       `json:"count"`
	LastError  string    `json:"lastError"`
	LastSeenAt time.Time `json:"lastSeenAt"`
}

type AnalyticsOverview struct {
	From     time.Time             `json:"from"`
	To       time.Time             `json:"to"`
	KPI      AnalyticsKPI          `json:"kpi"`
	Trend    []AnalyticsTrendPoint `json:"trend"`
	Models   []AnalyticsModelRow   `json:"models"`
	Users    []AnalyticsUserRow    `json:"users"`
	Failures []AnalyticsFailureRow `json:"failures"`
	Extras   AnalyticsExtrasStatus `json:"extras"`
}
