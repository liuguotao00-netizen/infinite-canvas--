package analytics

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/platform/kernel"
	"strings"
	"time"
)

// 财务口径：已结算账单服务端累加收入/成本，按模型与筛选时区自然日聚合。
type analyticsFinanceAcc struct {
	settled int
	costed  int
	revenue int64
	cost    int64
}

func (a *analyticsFinanceAcc) add(order *billingdto.OrderMetric) {
	if a == nil || order == nil {
		return
	}
	a.settled++
	a.revenue += order.ActualAmountMicrocredits
	a.cost += estimateCostMicrocredits(order)
	if order.CostConfigured {
		a.costed++
	}
}

func (a *analyticsFinanceAcc) finish() AnalyticsFinance {
	if a == nil {
		return AnalyticsFinance{}
	}
	finance := AnalyticsFinance{
		SettledOrders:       a.settled,
		CostedOrders:        a.costed,
		RevenueMicrocredits: a.revenue,
		CostMicrocredits:    a.cost,
	}
	if finance.RevenueMicrocredits > 0 || finance.CostMicrocredits > 0 {
		profit := finance.RevenueMicrocredits - finance.CostMicrocredits
		finance.ProfitMicrocredits = &profit
		if finance.RevenueMicrocredits > 0 {
			margin := float64(profit) / float64(finance.RevenueMicrocredits) * 100
			finance.ProfitMargin = &margin
		}
	}
	return finance
}

// analyticsFinanceState 按流式批次累积财务指标，保持与原先一次性汇总完全相同的口径：
// 仅统计已结算账单、按账单 ID 去重，并按模型与筛选时区自然日分别聚合。
type analyticsFinanceState struct {
	loc     *time.Location
	seen    map[string]bool
	overall *analyticsFinanceAcc
	byModel map[string]*analyticsFinanceAcc
	byDay   map[string]*analyticsFinanceAcc
}

func newAnalyticsFinanceState(loc *time.Location) *analyticsFinanceState {
	if loc == nil {
		loc = time.UTC
	}
	return &analyticsFinanceState{
		loc:     loc,
		seen:    map[string]bool{},
		overall: &analyticsFinanceAcc{},
		byModel: map[string]*analyticsFinanceAcc{},
		byDay:   map[string]*analyticsFinanceAcc{},
	}
}

func (s *analyticsFinanceState) add(order *billingdto.OrderMetric) {
	if s == nil || order == nil || order.Status != "settled" || s.seen[order.ID] {
		return
	}
	s.seen[order.ID] = true
	s.overall.add(order)
	modelKey := order.ModelKey + ":" + kernel.FirstNonEmpty(order.Capability, "unknown")
	if s.byModel[modelKey] == nil {
		s.byModel[modelKey] = &analyticsFinanceAcc{}
	}
	s.byModel[modelKey].add(order)
	at := analyticsOrderTime(*order)
	if !at.IsZero() {
		day := at.In(s.loc).Format(time.DateOnly)
		if s.byDay[day] == nil {
			s.byDay[day] = &analyticsFinanceAcc{}
		}
		s.byDay[day].add(order)
	}
}

func (s *analyticsFinanceState) finish() (AnalyticsFinance, map[string]AnalyticsFinance, map[string]int64) {
	if s == nil {
		return AnalyticsFinance{}, map[string]AnalyticsFinance{}, map[string]int64{}
	}
	models := make(map[string]AnalyticsFinance, len(s.byModel))
	for key, acc := range s.byModel {
		models[key] = acc.finish()
	}
	days := make(map[string]int64, len(s.byDay))
	for day, acc := range s.byDay {
		days[day] = acc.revenue
	}
	return s.overall.finish(), models, days
}

func analyticsOrderTime(order billingdto.OrderMetric) time.Time {
	if parsed, ok := parseAnalyticsTime(order.SettledAt); ok {
		return parsed
	}
	if parsed, ok := parseAnalyticsTime(order.CreatedAt); ok {
		return parsed
	}
	return time.Time{}
}

func parseAnalyticsTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func optionalRatioFloat(value, total int) *float64 {
	if total <= 0 {
		return nil
	}
	rate := float64(value) / float64(total)
	return &rate
}
