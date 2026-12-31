package analytics

import (
	"bytes"
	"context"
	"encoding/csv"
	"testing"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	logsdto "mfncanvas/internal/modules/logs/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
)

func TestAdminModelPerformanceSeriesFillRPMTPMAndChannelNames(t *testing.T) {
	fixedNow := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
	svc := Service{
		Now: func() time.Time { return fixedNow },
		ModelPerformance: func(_ context.Context, filter logsdto.ModelPerformanceFilter) (*logsdto.ModelPerformanceRawAggregate, error) {
			if filter.BucketSeconds != 300 {
				t.Fatalf("expected 300s bucket for 1h window, got %d", filter.BucketSeconds)
			}
			return &logsdto.ModelPerformanceRawAggregate{
				Summary: logsdto.ModelPerformanceSummary{
					TotalRequests:              120,
					SucceededRequests:          118,
					FailedRequests:             2,
					SuccessRate:                98.33,
					AvgFirstTokenMs:            520,
					AvgTokensPerSec:            84.5,
					InputTokens:                100000,
					OutputTokens:               20000,
					CachedTokens:               60000,
					TotalTokens:                120000,
					CacheHitRate:               60.0,
					EstimatedCostByCurrency:    map[string]int64{"USD": 450_000},
					SettledCreditsMicrocredits: 9_000_000,
				},
				Series: []logsdto.ModelPerformanceBucket{
					{
						BucketEpoch: fixedNow.Add(-10 * time.Minute).Unix(),
						Requests:    40,
						Succeeded:   40,
						SuccessRate: 100,
					},
				},
				Rows: []logsdto.ModelPerformanceRow{
					{
						ChannelID:       "ch-anthropic",
						Model:           "claude-sonnet-4",
						Capability:      "text",
						Requests:        120,
						Succeeded:       118,
						SuccessRate:     98.33,
						AvgTokensPerSec: 84.5,
					},
				},
			}, nil
		},
		ChannelNames: func(_ context.Context, ids []string) (map[string]string, error) {
			return map[string]string{"ch-anthropic": "Anthropic 官方直连"}, nil
		},
	}

	report, err := svc.AdminModelPerformance(context.Background(), usersdto.Actor{ID: "admin-1", Role: "admin"}, ModelPerformanceQuery{
		Window: "1h",
		TZ:     "Asia/Shanghai",
	})
	if err != nil {
		t.Fatalf("AdminModelPerformance: %v", err)
	}
	if report.Summary.RPM != 2 || report.Summary.TPM != 2000 {
		t.Fatalf("unexpected RPM/TPM: rpm=%.2f tpm=%.2f", report.Summary.RPM, report.Summary.TPM)
	}
	if len(report.Series) < 12 {
		t.Fatalf("expected filled 5m buckets for 1h window, got %d", len(report.Series))
	}
	if len(report.Rows) != 1 || report.Rows[0].ChannelName != "Anthropic 官方直连" {
		t.Fatalf("expected decorated channel name, got %+v", report.Rows)
	}
}

func TestAdminModelPerformanceCustomDateRange(t *testing.T) {
	var gotBucket int64
	svc := Service{
		Now: func() time.Time { return time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC) },
		ModelPerformance: func(_ context.Context, filter logsdto.ModelPerformanceFilter) (*logsdto.ModelPerformanceRawAggregate, error) {
			gotBucket = filter.BucketSeconds
			return &logsdto.ModelPerformanceRawAggregate{
				Summary: logsdto.ModelPerformanceSummary{EstimatedCostByCurrency: map[string]int64{}},
			}, nil
		},
	}
	report, err := svc.AdminModelPerformance(context.Background(), usersdto.Actor{ID: "admin-1", Role: "admin"}, ModelPerformanceQuery{
		From: "2026-07-25",
		To:   "2026-08-01",
		TZ:   "Asia/Shanghai",
	})
	if err != nil {
		t.Fatalf("AdminModelPerformance(custom): %v", err)
	}
	if report.Window != "custom" || gotBucket != 86400 || len(report.Series) != 8 {
		t.Fatalf("unexpected custom range result: window=%q bucket=%d series=%d", report.Window, gotBucket, len(report.Series))
	}
}

func TestAdminModelPerformance7dNaturalDayAlignmentWeightedSeriesAndCreditRows(t *testing.T) {
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	// 上海时间 2026-08-08 10:30:00（UTC 02:30:00）：7d 窗口应对齐 [2026-08-02 00:00+08, 2026-08-09 00:00+08) 共 7 个自然日。
	fixedNow := time.Date(2026, 8, 8, 10, 30, 0, 0, shanghai).UTC()
	day1 := time.Date(2026, 8, 2, 0, 0, 0, 0, shanghai)
	var gotTZ string
	svc := Service{
		Now: func() time.Time { return fixedNow },
		ModelPerformance: func(_ context.Context, filter logsdto.ModelPerformanceFilter) (*logsdto.ModelPerformanceRawAggregate, error) {
			gotTZ = filter.Timezone
			return &logsdto.ModelPerformanceRawAggregate{
				Summary: logsdto.ModelPerformanceSummary{
					TotalRequests:           12,
					SucceededRequests:       12,
					EstimatedCostByCurrency: map[string]int64{},
				},
				// 同自然日内的两条桶归并时，按请求数加权计算 AvgDurationMs 并基于 InputTokens 重算 CacheHitRate。
				Series: []logsdto.ModelPerformanceBucket{
					{
						BucketEpoch:     day1.Unix(),
						Requests:        2,
						Succeeded:       2,
						AvgDurationMs:   1000,
						AvgFirstTokenMs: 200,
						TTFTSampleCount: 2,
						InputTokens:     1000,
						TotalTokens:     1200,
						CachedTokens:    500,
					},
					{
						BucketEpoch:     day1.Add(6 * time.Hour).Unix(),
						Requests:        8,
						Succeeded:       8,
						AvgDurationMs:   2000,
						AvgFirstTokenMs: 700,
						TTFTSampleCount: 8,
						InputTokens:     3000,
						TotalTokens:     3800,
						CachedTokens:    2500,
					},
				},
				Rows: []logsdto.ModelPerformanceRow{
					{ChannelID: "ch-1", Model: "gpt-5", Capability: "text", Requests: 12, Succeeded: 12},
				},
			}, nil
		},
		ModelPerformanceCredits: func(_ context.Context, filter billingdto.ModelPerformanceCreditsFilter) (*billingdto.ModelPerformanceCreditsAggregate, error) {
			if filter.Timezone != "Asia/Shanghai" {
				t.Fatalf("expected billing credits filter timezone Asia/Shanghai, got %q", filter.Timezone)
			}
			return &billingdto.ModelPerformanceCreditsAggregate{
				TotalSettledCreditsMicrocredits: 900_000,
				Rows: []billingdto.ModelPerformanceCreditsRow{
					{ChannelID: "ch-1", Model: "gpt-5", Capability: "text", SettledCreditsMicrocredits: 600_000},
					// 未命中日志 Top 200 的历史已结算账单行必须追加到明细表。
					{ChannelID: "ch-2", Model: "sora-2", Capability: "video", SettledCreditsMicrocredits: 300_000},
				},
			}, nil
		},
	}

	report, err := svc.AdminModelPerformance(context.Background(), usersdto.Actor{ID: "admin", Role: "admin"}, ModelPerformanceQuery{
		Window: "7d",
		TZ:     "Asia/Shanghai",
	})
	if err != nil {
		t.Fatalf("AdminModelPerformance(7d): %v", err)
	}
	if gotTZ != "Asia/Shanghai" {
		t.Fatalf("got timezone=%q want Asia/Shanghai", gotTZ)
	}
	wantFrom := time.Date(2026, 8, 2, 0, 0, 0, 0, shanghai).UTC()
	wantTo := time.Date(2026, 8, 9, 0, 0, 0, 0, shanghai).UTC()
	if !report.From.Equal(wantFrom) || !report.To.Equal(wantTo) || len(report.Series) != 7 {
		t.Fatalf("7d natural day range mismatch: from=%v to=%v len=%d", report.From, report.To, len(report.Series))
	}
	// 加权耗时: (1000*2 + 2000*8) / 10 = 1800；加权 TTFT: (200*2 + 700*8) / 10 = 600；缓存命中率: 3000/4000 = 75%。
	firstBucket := report.Series[0]
	if firstBucket.AvgDurationMs != 1800 || firstBucket.AvgFirstTokenMs != 600 || firstBucket.CacheHitRate != 75 {
		t.Fatalf("unexpected merged day bucket: %+v", firstBucket)
	}
	// 明细表算力之和必须严格等于顶部总算力。
	var sumCredits int64
	for _, r := range report.Rows {
		sumCredits += r.SettledCreditsMicrocredits
	}
	if len(report.Rows) != 2 || sumCredits != report.Summary.SettledCreditsMicrocredits {
		t.Fatalf("rows credits sum=%d want %d rows=%+v", sumCredits, report.Summary.SettledCreditsMicrocredits, report.Rows)
	}
}

func TestWriteAdminAnalyticsCSVFiltersToCreateLogsOnly(t *testing.T) {
	base := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	svc := Service{
		Export: func(_ context.Context, _ logsdto.AnalyticsFilter, _ time.Time, afterID string, _ int) ([]logsdto.CallMetric, error) {
			if afterID != "" {
				return nil, nil
			}
			return []logsdto.CallMetric{
				{ID: "l1", RequestKind: logsdto.ApiCallRequestKindCreate, KindLabel: "模型生成", Status: "succeeded", CreatedAt: base},
				{ID: "l2", RequestKind: logsdto.ApiCallRequestKindPoll, KindLabel: "状态查询", Status: "succeeded", CreatedAt: base.Add(time.Second)},
				{ID: "l3", RequestKind: logsdto.ApiCallRequestKindDownload, KindLabel: "结果下载", Status: "succeeded", CreatedAt: base.Add(2 * time.Second)},
			}, nil
		},
	}
	var buf bytes.Buffer
	if err := svc.WriteAdminAnalyticsCSV(context.Background(), &buf, usersdto.Actor{ID: "a", Role: "admin"}, Query{}, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(buf.Bytes(), []byte("\xEF\xBB\xBF")))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected header + 1 create row (skipping poll/download), got %d rows: %v", len(rows), rows)
	}
}

func TestMergePerformanceCreditsDoesNotDoubleCountMultiCurrencyRows(t *testing.T) {
	fixedNow := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
	svc := Service{
		Now: func() time.Time { return fixedNow },
		ModelPerformance: func(_ context.Context, _ logsdto.ModelPerformanceFilter) (*logsdto.ModelPerformanceRawAggregate, error) {
			return &logsdto.ModelPerformanceRawAggregate{
				Summary: logsdto.ModelPerformanceSummary{
					TotalRequests:           10,
					SucceededRequests:       10,
					EstimatedCostByCurrency: map[string]int64{"CNY": 300_000, "USD": 120_000},
				},
				// 同一 (channel_id, model, capability) 因按币种拆行出现 CNY 与 USD 两行明细。
				Rows: []logsdto.ModelPerformanceRow{
					{ChannelID: "ch-1", Model: "gpt-5", Capability: "text", Currency: "CNY", Requests: 6, Succeeded: 6, EstimatedCostMicros: 300_000},
					{ChannelID: "ch-1", Model: "gpt-5", Capability: "text", Currency: "USD", Requests: 4, Succeeded: 4, EstimatedCostMicros: 120_000},
				},
			}, nil
		},
		ModelPerformanceCredits: func(_ context.Context, _ billingdto.ModelPerformanceCreditsFilter) (*billingdto.ModelPerformanceCreditsAggregate, error) {
			return &billingdto.ModelPerformanceCreditsAggregate{
				TotalSettledCreditsMicrocredits: 500_000,
				Rows: []billingdto.ModelPerformanceCreditsRow{
					{ChannelID: "ch-1", Model: "gpt-5", Capability: "text", SettledCreditsMicrocredits: 500_000},
				},
			}, nil
		},
	}

	report, err := svc.AdminModelPerformance(context.Background(), usersdto.Actor{ID: "admin-1", Role: "admin"}, ModelPerformanceQuery{Window: "24h"})
	if err != nil {
		t.Fatalf("AdminModelPerformance: %v", err)
	}
	if len(report.Rows) != 2 {
		t.Fatalf("expected 2 currency rows, got %d", len(report.Rows))
	}
	var sumCredits int64
	for _, r := range report.Rows {
		sumCredits += r.SettledCreditsMicrocredits
	}
	if sumCredits != 500_000 {
		t.Fatalf("multi-currency rows double-counted credits: sum=%d want 500000 rows=%+v", sumCredits, report.Rows)
	}
	if report.Rows[0].Currency != "CNY" || report.Rows[0].EstimatedCostMicros != 300_000 ||
		report.Rows[1].Currency != "USD" || report.Rows[1].EstimatedCostMicros != 120_000 {
		t.Fatalf("unexpected currency cost rows: %+v", report.Rows)
	}
}
