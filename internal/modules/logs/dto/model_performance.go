package dto

import "time"

// ModelPerformanceFilter 是模型性能与消耗聚合查询的规范过滤条件。
type ModelPerformanceFilter struct {
	From          time.Time
	To            time.Time
	BucketSeconds int64
	// Timezone 为经 time.LoadLocation 校验后的合法 IANA 时区名（用于按天分桶 DATE_TRUNC 对齐自然日）。
	Timezone   string
	Capability string
	ChannelID  string
	Model      string
}

// ModelPerformanceSummary 是时间窗口内全量或筛选后的核心性能与消耗汇总。
type ModelPerformanceSummary struct {
	TotalRequests              int64            `json:"totalRequests"`
	SucceededRequests          int64            `json:"succeededRequests"`
	FailedRequests             int64            `json:"failedRequests"`
	SuccessRate                float64          `json:"successRate"`
	AvgDurationMs              int64            `json:"avgDurationMs"`
	P95DurationMs              int64            `json:"p95DurationMs"`
	AvgFirstTokenMs            int64            `json:"avgFirstTokenMs"`
	P95FirstTokenMs            int64            `json:"p95FirstTokenMs"`
	TTFTSampleCount            int64            `json:"ttftSampleCount"`
	AvgTokensPerSec            float64          `json:"avgTokensPerSec"`
	RPM                        float64          `json:"rpm"`
	TPM                        float64          `json:"tpm"`
	InputTokens                int64            `json:"inputTokens"`
	OutputTokens               int64            `json:"outputTokens"`
	CachedTokens               int64            `json:"cachedTokens"`
	CacheWriteTokens           int64            `json:"cacheWriteTokens"`
	TotalTokens                int64            `json:"totalTokens"`
	CacheHitRate               float64          `json:"cacheHitRate"`
	FailoverRequests           int64            `json:"failoverRequests"`
	EstimatedCostByCurrency    map[string]int64 `json:"estimatedCostByCurrency"`
	SettledCreditsMicrocredits int64            `json:"settledCreditsMicrocredits"`
}

// ModelPerformanceBucket 是按时间桶聚合的趋势数据点。
type ModelPerformanceBucket struct {
	BucketEpoch                int64   `json:"bucketEpoch"`
	Label                      string  `json:"label"`
	Requests                   int64   `json:"requests"`
	Succeeded                  int64   `json:"succeeded"`
	Failed                     int64   `json:"failed"`
	SuccessRate                float64 `json:"successRate"`
	AvgDurationMs              int64   `json:"avgDurationMs"`
	AvgFirstTokenMs            int64   `json:"avgFirstTokenMs"`
	AvgTokensPerSec            float64 `json:"avgTokensPerSec"`
	InputTokens                int64   `json:"inputTokens,omitempty"`
	TotalTokens                int64   `json:"totalTokens"`
	CachedTokens               int64   `json:"cachedTokens"`
	CacheHitRate               float64 `json:"cacheHitRate"`
	FailoverRequests           int64   `json:"failoverRequests"`
	SettledCreditsMicrocredits int64   `json:"settledCreditsMicrocredits"`
	// 以下内部聚合字段仅供按天时间桶归并时精确重算加权耗时与 tok/s，不序列化输出到前端。
	TTFTSampleCount int64 `json:"-"`
	GenOutputTokens int64 `json:"-"`
	GenDurationMs   int64 `json:"-"`
}

// ModelPerformanceRow 是单个 (channel_id, model, capability) 的性能与消耗明细行。
type ModelPerformanceRow struct {
	ChannelID                  string  `json:"channelId"`
	ChannelName                string  `json:"channelName"`
	Model                      string  `json:"model"`
	Capability                 string  `json:"capability"`
	Requests                   int64   `json:"requests"`
	Succeeded                  int64   `json:"succeeded"`
	Failed                     int64   `json:"failed"`
	SuccessRate                float64 `json:"successRate"`
	AvgDurationMs              int64   `json:"avgDurationMs"`
	P95DurationMs              int64   `json:"p95DurationMs"`
	AvgFirstTokenMs            int64   `json:"avgFirstTokenMs"`
	P95FirstTokenMs            int64   `json:"p95FirstTokenMs"`
	AvgTokensPerSec            float64 `json:"avgTokensPerSec"`
	InputTokens                int64   `json:"inputTokens"`
	OutputTokens               int64   `json:"outputTokens"`
	CachedTokens               int64   `json:"cachedTokens"`
	CacheWriteTokens           int64   `json:"cacheWriteTokens"`
	TotalTokens                int64   `json:"totalTokens"`
	CacheHitRate               float64 `json:"cacheHitRate"`
	FailoverRequests           int64   `json:"failoverRequests"`
	EstimatedCostMicros        int64   `json:"estimatedCostMicros"`
	Currency                   string  `json:"currency"`
	SettledCreditsMicrocredits int64   `json:"settledCreditsMicrocredits"`
}

// ModelPerformanceRawAggregate 是日志仓储直接产出的原始聚合载荷，供 analytics 层补齐时间桶与渠道装饰。
type ModelPerformanceRawAggregate struct {
	Summary ModelPerformanceSummary
	Series  []ModelPerformanceBucket
	Rows    []ModelPerformanceRow
}

// ModelPerformanceReport 是管理端模型性能监控大盘接口的完整响应结构。
type ModelPerformanceReport struct {
	Window        string                   `json:"window"`
	From          time.Time                `json:"from"`
	To            time.Time                `json:"to"`
	BucketSeconds int64                    `json:"bucketSeconds"`
	Summary       ModelPerformanceSummary  `json:"summary"`
	Series        []ModelPerformanceBucket `json:"series"`
	Rows          []ModelPerformanceRow    `json:"rows"`
}
