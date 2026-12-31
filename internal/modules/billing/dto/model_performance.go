package dto

import "time"

// ModelPerformanceCreditsFilter 是模型性能大盘查询 billing_orders 已结算算力的只读筛选条件。
type ModelPerformanceCreditsFilter struct {
	From          time.Time
	To            time.Time
	BucketSeconds int64
	// Timezone 为经 time.LoadLocation 校验后的合法 IANA 时区名（用于按天分桶 DATE_TRUNC 对齐自然日）。
	Timezone   string
	Capability string
	ChannelID  string
	Model      string
}

// ModelPerformanceCreditsRow 是按最终成交 (channel_id, model, capability) 聚合的已结算算力行。
type ModelPerformanceCreditsRow struct {
	ChannelID                  string
	Model                      string
	Capability                 string
	SettledCreditsMicrocredits int64
}

// ModelPerformanceCreditsAggregate 是 billing 模块为性能大盘输出的纯单表已结算算力聚合。
type ModelPerformanceCreditsAggregate struct {
	TotalSettledCreditsMicrocredits int64
	ByBucketEpoch                   map[int64]int64
	Rows                            []ModelPerformanceCreditsRow
}
