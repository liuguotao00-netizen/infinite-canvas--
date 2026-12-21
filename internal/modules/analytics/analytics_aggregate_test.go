package analytics

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	usersdto "mfncanvas/internal/modules/users/dto"

	generationdto "mfncanvas/internal/modules/generation/dto"

	logsdto "mfncanvas/internal/modules/logs/dto"

	taskstate "mfncanvas/internal/shared/taskstate"
	"testing"
	"time"
)

// TestAnalyticsAccumulatorMatchesOverviewContract 锁定流式聚合后的 KPI/趋势/模型/用户/失败口径，
// 防止分页改造后指标字段或排序发生退化。
func TestAnalyticsAccumulatorMatchesOverviewContract(t *testing.T) {
	loc := time.UTC
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, loc)
	to := from.AddDate(0, 0, 2)
	filter := logsdto.AnalyticsFilter{From: from, To: to, Location: loc}
	acc := newAnalyticsAccumulator(filter)

	acc.addTask(generationdto.TaskMetric{UserID: "u1", Type: "image", Status: taskstate.TaskStatusSucceeded, Model: "m-img", CreatedAt: from.Add(2 * time.Hour)})
	acc.addTask(generationdto.TaskMetric{UserID: "u1", Type: "canvas_text", Status: taskstate.TaskStatusFailed, Model: "m-txt", CreatedAt: from.Add(3 * time.Hour)})
	acc.addTask(generationdto.TaskMetric{UserID: "u2", Type: "video", Status: taskstate.TaskStatusSucceeded, Model: "m-vid", CreatedAt: from.AddDate(0, 0, 1).Add(time.Hour)})

	acc.addCreateLog(logsdto.CallMetric{
		UserID: "u1", Model: "m-img", Capability: "image", RequestKind: "create",
		Status: "succeeded", DurationMs: 100, UsageAvailable: true,
		InputTokens: 10, OutputTokens: 20, CachedTokens: 3, MediaCount: 2,
		CreatedAt: from.Add(4 * time.Hour),
	})
	acc.addCreateLog(logsdto.CallMetric{
		UserID: "u2", Model: "m-vid", Capability: "", RequestKind: "create",
		Status: "failed", StatusCode: 500, Error: "timeout",
		DurationMs: 300, VideoSeconds: 5, CreatedAt: from.AddDate(0, 0, 1).Add(2 * time.Hour),
	})
	// poll 日志必须被累加器忽略，不得污染请求/耗时/失败统计。
	acc.addCreateLog(logsdto.CallMetric{
		UserID: "u1", Model: "m-img", Capability: "image", RequestKind: "poll",
		Status: "failed", Error: "poll error", StatusCode: 500, CreatedAt: from.Add(5 * time.Hour),
	})

	acc.addBillingOrder(billingdto.OrderMetric{
		ID: "order-1", Status: "settled", ModelKey: "m-img", Capability: "image",
		ActualAmountMicrocredits: 1000, SettledAt: from.Add(6 * time.Hour).Format(time.RFC3339),
	})
	// 重复订单 ID 必须去重。
	acc.addBillingOrder(billingdto.OrderMetric{
		ID: "order-1", Status: "settled", ModelKey: "m-img", Capability: "image",
		ActualAmountMicrocredits: 1000, SettledAt: from.Add(6 * time.Hour).Format(time.RFC3339),
	})

	overview := acc.buildOverview(filter, map[string]usersdto.Name{"u1": {ID: "u1", Username: "alice"}}, nil, AnalyticsExtrasStatus{}, 2, 9000)
	if overview.KPI.ActiveUsers != 2 || overview.KPI.GenerationTasks != 3 || overview.KPI.UpstreamRequests != 2 {
		t.Fatalf("kpi=%+v", overview.KPI)
	}
	if overview.KPI.SuccessRate == nil || *overview.KPI.SuccessRate != 0.5 || overview.KPI.P95DurationMs != 100 {
		t.Fatalf("kpi rates=%+v", overview.KPI)
	}
	if overview.KPI.Finance.SettledOrders != 1 || overview.KPI.Finance.RevenueMicrocredits != 1000 {
		t.Fatalf("finance=%+v", overview.KPI.Finance)
	}
	if len(overview.Trend) != 2 || overview.Trend[0].Tasks != 2 || overview.Trend[0].Requests != 1 || overview.Trend[0].ConsumedMicrocredits != 1000 {
		t.Fatalf("trend=%+v", overview.Trend)
	}
	if len(overview.Models) != 4 {
		t.Fatalf("models=%+v", overview.Models)
	}
	foundUnknown := false
	for _, row := range overview.Models {
		if row.Model == "m-vid" && row.Capability == "" && row.Requests == 1 && row.VideoSeconds == 5 {
			foundUnknown = true
		}
	}
	if !foundUnknown {
		t.Fatalf("empty capability row should retain raw capability: %+v", overview.Models)
	}
	if len(overview.Users) != 2 {
		t.Fatalf("users=%+v", overview.Users)
	}
	if len(overview.Failures) != 1 || overview.Failures[0].Type != "超时" || overview.Failures[0].Count != 1 {
		t.Fatalf("failures=%+v", overview.Failures)
	}
}
