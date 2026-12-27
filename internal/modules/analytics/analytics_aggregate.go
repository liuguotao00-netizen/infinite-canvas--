package analytics

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/kernel"

	generationdto "mfncanvas/internal/modules/generation/dto"

	logsdto "mfncanvas/internal/modules/logs/dto"

	"math/rand/v2"
	taskstate "mfncanvas/internal/shared/taskstate"
	"sort"
	"strings"
	"time"
)

// durationReservoir 使用确定性蓄水池抽样（Algorithm R）维护最多 maxAnalyticsDurationSamples 个耗时样本，
// 避免按时间升序分页流式聚合时超过 10 万条直接截断导致的头部时间偏差。
type durationReservoir struct {
	samples []int32
	seen    int64
	rng     *rand.Rand
}

func newDurationReservoir() durationReservoir {
	return durationReservoir{
		rng: rand.New(rand.NewPCG(0x6d666e63616e7661, 0x73616e616c797469)),
	}
}

func (r *durationReservoir) add(sample int32) {
	r.seen++
	if len(r.samples) < maxAnalyticsDurationSamples {
		r.samples = append(r.samples, sample)
		return
	}
	if r.rng == nil {
		r.rng = rand.New(rand.NewPCG(0x6d666e63616e7661, 0x73616e616c797469))
	}
	if idx := r.rng.Int64N(r.seen); idx < int64(len(r.samples)) {
		r.samples[idx] = sample
	}
}

// analyticsAccumulator 在一个筛选区间内按批消费任务、create 根日志与已结算账单。
// 它只保留聚合所需的计数器、去重集合与蓄水池抽样耗时列表，避免把 366 天明细整表装入内存。
type analyticsAccumulator struct {
	filter logsdto.AnalyticsFilter
	loc    *time.Location

	activeUsers map[string]bool
	activeDaily map[string]map[string]bool
	trend       map[string]*analyticsTrendBucket
	models      map[string]*analyticsModelAcc
	users       map[string]*analyticsUserAcc
	failures    map[string]*AnalyticsFailureRow
	finance     *analyticsFinanceState

	taskTotal int
	requests  int
	success   int
	durations durationReservoir
}

const maxAnalyticsDurationSamples = 100_000

func clampDurationSampleMs(value int64) int32 {
	if value < 0 {
		return 0
	}
	if value > int64(^uint32(0)>>1) {
		return int32(^uint32(0) >> 1)
	}
	return int32(value)
}

type analyticsTrendBucket struct {
	tasks    int
	requests int
	success  int
	users    map[string]bool
	consumed int64
}

type analyticsModelAcc struct {
	key       string
	row       AnalyticsModelRow
	users     map[string]bool
	taskOK    int
	reqOK     int
	durations durationReservoir
}

type analyticsUserAcc struct {
	userID string
	tasks  int
	days   map[string]bool
	models map[string]int
}

func newAnalyticsAccumulator(filter logsdto.AnalyticsFilter) *analyticsAccumulator {
	loc := filter.Loc()
	if loc == nil {
		loc = time.UTC
	}
	return &analyticsAccumulator{
		filter:      filter,
		loc:         loc,
		activeUsers: map[string]bool{},
		activeDaily: map[string]map[string]bool{},
		trend:       map[string]*analyticsTrendBucket{},
		models:      map[string]*analyticsModelAcc{},
		users:       map[string]*analyticsUserAcc{},
		failures:    map[string]*AnalyticsFailureRow{},
		finance:     newAnalyticsFinanceState(loc),
		durations:   newDurationReservoir(),
	}
}

func (a *analyticsAccumulator) dayKey(at time.Time) string {
	return at.In(a.loc).Format(time.DateOnly)
}

func (a *analyticsAccumulator) trendBucket(day string) *analyticsTrendBucket {
	if bucket, ok := a.trend[day]; ok {
		return bucket
	}
	bucket := &analyticsTrendBucket{users: map[string]bool{}}
	a.trend[day] = bucket
	return bucket
}

func (a *analyticsAccumulator) addActive(userID string, at time.Time) {
	if userID == "" {
		return
	}
	a.activeUsers[userID] = true
	day := a.dayKey(at)
	if a.activeDaily[day] == nil {
		a.activeDaily[day] = map[string]bool{}
	}
	a.activeDaily[day][userID] = true
}

func (a *analyticsAccumulator) modelAcc(modelName, capability string) *analyticsModelAcc {
	keyCapability := capability
	if keyCapability == "" {
		keyCapability = "unknown"
	}
	key := modelName + ":" + keyCapability
	if acc, ok := a.models[key]; ok {
		return acc
	}
	// 注意：map 键使用 unknown 兜底，但响应 Capability 保留原始值，保持与历史口径一致。
	acc := &analyticsModelAcc{
		key:       key,
		row:       AnalyticsModelRow{Model: kernel.FirstNonEmpty(modelName, "未识别模型"), Capability: capability},
		users:     map[string]bool{},
		durations: newDurationReservoir(),
	}
	a.models[key] = acc
	return acc
}

func (a *analyticsAccumulator) userAcc(userID string) *analyticsUserAcc {
	if acc, ok := a.users[userID]; ok {
		return acc
	}
	acc := &analyticsUserAcc{userID: userID, days: map[string]bool{}, models: map[string]int{}}
	a.users[userID] = acc
	return acc
}

// addTask 累积单个任务对 KPI、趋势、模型与用户维度的贡献。
func (a *analyticsAccumulator) addTask(task generationdto.TaskMetric) {
	a.taskTotal++
	day := a.dayKey(task.CreatedAt)
	bucket := a.trendBucket(day)
	bucket.tasks++
	if task.UserID != "" {
		bucket.users[task.UserID] = true
	}
	a.addActive(task.UserID, task.CreatedAt)

	modelRow := a.modelAcc(task.Model, capabilityFromTaskTypeLocal(task.Type))
	modelRow.row.Tasks++
	if task.Status == taskstate.TaskStatusSucceeded {
		modelRow.taskOK++
	}
	if task.UserID != "" {
		modelRow.users[task.UserID] = true

		user := a.userAcc(task.UserID)
		user.tasks++
		user.days[day] = true
		if task.Model != "" {
			user.models[task.Model]++
		}
	}
}

// addCreateLog 只消费 create 根日志；poll/download 等附属日志不参与运营总览。
func (a *analyticsAccumulator) addCreateLog(logItem logsdto.CallMetric) {
	if logItem.RequestKind != "create" {
		return
	}
	a.requests++
	success := logItem.Status == "succeeded"
	if success {
		a.success++
	}
	sampleMs := clampDurationSampleMs(logItem.DurationMs)
	a.durations.add(sampleMs)

	day := a.dayKey(logItem.CreatedAt)
	bucket := a.trendBucket(day)
	bucket.requests++
	if success {
		bucket.success++
	}
	if logItem.UserID != "" {
		bucket.users[logItem.UserID] = true
	}
	a.addActive(logItem.UserID, logItem.CreatedAt)

	modelRow := a.modelAcc(logItem.Model, logItem.Capability)
	modelRow.row.Requests++
	if success {
		modelRow.reqOK++
	}
	if logItem.UserID != "" {
		modelRow.users[logItem.UserID] = true
	}
	modelRow.durations.add(sampleMs)
	if logItem.UsageAvailable {
		modelRow.row.UsageAvailable = true
		modelRow.row.InputTokens += logItem.InputTokens
		modelRow.row.OutputTokens += logItem.OutputTokens
		modelRow.row.CachedTokens += logItem.CachedTokens
	}
	modelRow.row.MediaCount += logItem.MediaCount
	modelRow.row.VideoSeconds += logItem.VideoSeconds

	if logItem.UserID != "" {
		user := a.userAcc(logItem.UserID)
		user.days[day] = true
		if logItem.Model != "" {
			user.models[logItem.Model]++
		}
	}

	if logItem.Status != "failed" && strings.TrimSpace(logItem.Error) == "" {
		return
	}
	errType := classifyAPICallError(logItem)
	key := errType + ":" + logItem.Model
	row, ok := a.failures[key]
	if !ok {
		row = &AnalyticsFailureRow{Type: errType, Model: kernel.FirstNonEmpty(logItem.Model, "未识别模型")}
		a.failures[key] = row
	}
	row.Count++
	if row.LastSeenAt.IsZero() || !logItem.CreatedAt.Before(row.LastSeenAt) {
		row.LastError = kernel.FirstNonEmpty(logItem.Error, logItem.ErrorCode)
		row.LastSeenAt = logItem.CreatedAt
	}
}

// addBillingOrder 先按账单结算/创建时间过滤区间，再交给财务累加器做去重与模型/按日聚合。
func (a *analyticsAccumulator) addBillingOrder(order billingdto.OrderMetric) {
	if !a.filter.From.IsZero() || !a.filter.To.IsZero() {
		atText := order.SettledAt
		if strings.TrimSpace(atText) == "" {
			atText = order.CreatedAt
		}
		// 与账单持久化字段一致：仅在时间成功解析时做区间过滤；解析失败保留该账单。
		if at, ok := parseAnalyticsTime(atText); ok {
			if !a.filter.From.IsZero() && at.Before(a.filter.From) {
				return
			}
			if !a.filter.To.IsZero() && !at.Before(a.filter.To) {
				return
			}
		}
	}
	a.finance.add(&order)
}

func (a *analyticsAccumulator) activeWindows(endDay time.Time) (int, int, int) {
	countWindow := func(days int) int {
		startKey := endDay.AddDate(0, 0, -(days - 1)).Format(time.DateOnly)
		endKey := endDay.Format(time.DateOnly)
		seen := map[string]bool{}
		for day, users := range a.activeDaily {
			if day < startKey || day > endKey {
				continue
			}
			for userID := range users {
				seen[userID] = true
			}
		}
		return len(seen)
	}
	return countWindow(1), countWindow(7), countWindow(30)
}

// buildOverview 在所有批次消费完成后生成与前端合同一致的运营总览 DTO。
func (a *analyticsAccumulator) buildOverview(filter logsdto.AnalyticsFilter, userByID map[string]usersdto.Name, extras map[string]AnalyticsUserExtra, extrasStatus AnalyticsExtrasStatus, queued, totalBalance int64) *AnalyticsOverview {
	finance, financeByModel, financeByDay := a.finance.finish()
	for day, consumed := range financeByDay {
		bucket := a.trendBucket(day)
		bucket.consumed = consumed
	}
	// 趋势按筛选时区补齐区间内每一天，避免前端空区间误判。
	keys := make([]string, 0)
	if !filter.From.IsZero() && !filter.To.IsZero() {
		start := filter.From.In(a.loc)
		startDay := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, a.loc)
		for day := startDay; day.Before(filter.To); day = day.AddDate(0, 0, 1) {
			key := day.Format(time.DateOnly)
			a.trendBucket(key)
			keys = append(keys, key)
		}
	} else {
		for day := range a.trend {
			keys = append(keys, day)
		}
		sort.Strings(keys)
	}
	trend := make([]AnalyticsTrendPoint, 0, len(keys))
	for _, day := range keys {
		bucket := a.trend[day]
		if bucket == nil {
			continue
		}
		trend = append(trend, AnalyticsTrendPoint{
			Day:                  day,
			Tasks:                bucket.tasks,
			Requests:             bucket.requests,
			ActiveUsers:          len(bucket.users),
			RequestSuccessRate:   optionalRatioFloat(bucket.success, bucket.requests),
			ConsumedMicrocredits: bucket.consumed,
		})
	}

	models := make([]AnalyticsModelRow, 0, len(a.models))
	for key, acc := range a.models {
		row := acc.row
		row.UniqueUsers = len(acc.users)
		row.TaskSuccessRate = optionalRatioFloat(acc.taskOK, row.Tasks)
		row.RequestSuccessRate = optionalRatioFloat(acc.reqOK, row.Requests)
		row.P50DurationMs = percentileInt32(acc.durations.samples, 0.5)
		row.P95DurationMs = percentileInt32(acc.durations.samples, 0.95)
		row.Finance = financeByModel[key]
		models = append(models, row)
	}
	sort.Slice(models, func(i, j int) bool {
		if models[i].Requests == models[j].Requests {
			return models[i].Model < models[j].Model
		}
		return models[i].Requests > models[j].Requests
	})

	users := make([]AnalyticsUserRow, 0, len(a.users))
	for userID, acc := range a.users {
		name := userID
		if user, ok := userByID[userID]; ok && strings.TrimSpace(user.Username) != "" {
			name = user.Username
		}
		row := AnalyticsUserRow{
			UserID:     userID,
			Name:       name,
			ActiveDays: len(acc.days),
			Tasks:      acc.tasks,
		}
		if extra, ok := extras[userID]; ok {
			row.AgentMessages = extra.AgentMessages
			row.CanvasDays = extra.CanvasDays
			row.Assets = int(extra.Assets)
			row.Resources = int(extra.Resources)
		}
		bestModel, bestCount := "", 0
		for modelName, count := range acc.models {
			if count > bestCount || (count == bestCount && modelName < bestModel) {
				bestModel, bestCount = modelName, count
			}
		}
		row.CommonModel = bestModel
		users = append(users, row)
	}
	sort.Slice(users, func(i, j int) bool {
		if users[i].Tasks == users[j].Tasks {
			return users[i].Name < users[j].Name
		}
		return users[i].Tasks > users[j].Tasks
	})

	failures := make([]AnalyticsFailureRow, 0, len(a.failures))
	for _, row := range a.failures {
		failures = append(failures, *row)
	}
	sort.Slice(failures, func(i, j int) bool {
		if failures[i].Count == failures[j].Count {
			return failures[i].LastSeenAt.After(failures[j].LastSeenAt)
		}
		return failures[i].Count > failures[j].Count
	})

	endDay := filter.To.Add(-time.Second).In(a.loc)
	dau, wau, mau := a.activeWindows(endDay)
	overview := &AnalyticsOverview{
		From:     filter.From,
		To:       filter.To,
		Trend:    trend,
		Models:   models,
		Users:    users,
		Failures: failures,
		Extras:   extrasStatus,
	}
	overview.KPI = AnalyticsKPI{
		ActiveUsers:              len(a.activeUsers),
		DAU:                      dau,
		WAU:                      wau,
		MAU:                      mau,
		GenerationTasks:          a.taskTotal,
		UpstreamRequests:         a.requests,
		SuccessRate:              optionalRatioFloat(a.success, a.requests),
		P95DurationMs:            percentileInt32(a.durations.samples, 0.95),
		CurrentQueuedTasks:       queued,
		Finance:                  finance,
		TotalBalanceMicrocredits: totalBalance,
	}
	return overview
}

func capabilityFromTaskTypeLocal(taskType string) string {
	switch {
	case strings.Contains(taskType, "video"):
		return "video"
	case strings.Contains(taskType, "image"):
		return "image"
	case strings.Contains(taskType, "audio"):
		return "audio"
	case strings.Contains(taskType, "text"):
		return "text"
	default:
		return ""
	}
}

func classifyAPICallError(logItem logsdto.CallMetric) string {
	message := strings.ToLower(logItem.Error + " " + logItem.ErrorCode)
	switch {
	case strings.Contains(message, "timeout") || strings.Contains(message, "超时") || strings.Contains(message, "deadline"):
		return "超时"
	case logItem.StatusCode == 401 || logItem.StatusCode == 403 || strings.Contains(message, "unauthorized") || strings.Contains(message, "invalid_api_key"):
		return "鉴权"
	case logItem.StatusCode == 429 || strings.Contains(message, "rate limit") || strings.Contains(message, "too many"):
		return "限流"
	case logItem.StatusCode >= 500 || strings.Contains(message, "upstream") || strings.Contains(message, "provider"):
		return "上游失败"
	default:
		return "请求失败"
	}
}
