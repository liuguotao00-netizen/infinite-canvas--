package analytics

import (
	"testing"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
)

// TestDurationReservoirEliminatesHeadBiasOver100k 验证超过 10 万条递增耗时流式聚合时，
// 蓄水池抽样保留全时间区间均匀样本，不再像头截断那样丢失后半段高耗时。
func TestDurationReservoirEliminatesHeadBiasOver100k(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	filter := logsdto.AnalyticsFilter{From: base, To: base.Add(24 * time.Hour)}
	acc := newAnalyticsAccumulator(filter)

	// 前 100,000 条耗时 100ms，后 100,000 条耗时 5000ms。
	for i := 0; i < 100_000; i++ {
		acc.addCreateLog(logsdto.CallMetric{
			ID:          "early",
			RequestKind: "create",
			Status:      "succeeded",
			Model:       "m1",
			Capability:  "image",
			DurationMs:  100,
			CreatedAt:   base,
		})
	}
	for i := 0; i < 100_000; i++ {
		acc.addCreateLog(logsdto.CallMetric{
			ID:          "late",
			RequestKind: "create",
			Status:      "succeeded",
			Model:       "m1",
			Capability:  "image",
			DurationMs:  5000,
			CreatedAt:   base.Add(time.Hour),
		})
	}

	overview := acc.buildOverview(filter, nil, nil, AnalyticsExtrasStatus{}, 0, 0)
	if overview.KPI.P95DurationMs != 5000 {
		t.Fatalf("reservoir sampling must reflect late 5000ms tail in P95, got %d", overview.KPI.P95DurationMs)
	}
	if len(acc.durations.samples) != maxAnalyticsDurationSamples {
		t.Fatalf("reservoir must stay bounded at %d, got %d", maxAnalyticsDurationSamples, len(acc.durations.samples))
	}
}
