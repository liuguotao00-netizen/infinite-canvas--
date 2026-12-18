package analytics

import (
	"bytes"
	"encoding/csv"
	"sort"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/httpx"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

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
}

// AdminAnalytics 运营总览：基于 api_call_logs（create 根日志）、tasks 与已结算账单聚合。
func AdminAnalytics(actor model.AuthUser, query Query) (*AnalyticsOverview, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	filter := NormalizeFilter(query)
	tasks, err := repository.AnalyticsTasks(filter)
	if err != nil {
		return nil, err
	}
	logs, err := repository.AnalyticsAPICallLogs(filter)
	if err != nil {
		return nil, err
	}
	createLogs := make([]model.ApiCallLog, 0, len(logs))
	for _, logItem := range logs {
		if logItem.RequestKind == model.ApiCallRequestKindCreate {
			createLogs = append(createLogs, logItem)
		}
	}
	orders, err := repository.AnalyticsSettledBillingOrders(filter)
	if err != nil {
		return nil, err
	}
	finance, financeByModel, financeByDay := summarizeAnalyticsFinance(orders, filter)
	totalBalance, _ := repository.TotalCreditBalance()
	queued, _ := repository.CurrentQueuedTaskCount()

	activeUserSet := map[string]bool{}
	for _, task := range tasks {
		if task.UserID != "" {
			activeUserSet[task.UserID] = true
		}
	}
	for _, logItem := range createLogs {
		if logItem.UserID != "" {
			activeUserSet[logItem.UserID] = true
		}
	}
	userIDs := make([]string, 0, len(activeUserSet))
	for id := range activeUserSet {
		userIDs = append(userIDs, id)
	}
	users, _ := repository.UsersByIDsList(userIDs)
	userByID := make(map[string]model.User, len(users))
	for _, user := range users {
		userByID[user.ID] = user
	}
	extras, _ := repository.AnalyticsUserExtras(filter, userIDs)

	requests := len(createLogs)
	success := 0
	durations := make([]int64, 0, requests)
	for _, logItem := range createLogs {
		if logItem.Status == model.ApiCallStatusSucceeded {
			success++
		}
		durations = append(durations, logItem.DurationMs)
	}
	loc := filter.Loc()
	endDay := filter.To.Add(-time.Second).In(loc)
	dau, wau, mau := analyticsActiveWindows(filter, tasks, createLogs, endDay)
	overview := &AnalyticsOverview{From: filter.From, To: filter.To}
	overview.KPI = AnalyticsKPI{
		ActiveUsers:              len(activeUserSet),
		DAU:                      dau,
		WAU:                      wau,
		MAU:                      mau,
		GenerationTasks:          len(tasks),
		UpstreamRequests:         requests,
		SuccessRate:              optionalRatioFloat(success, requests),
		P95DurationMs:            percentile(durations, 0.95),
		CurrentQueuedTasks:       queued,
		Finance:                  finance,
		TotalBalanceMicrocredits: totalBalance,
	}
	overview.Trend = buildAnalyticsTrend(filter, tasks, createLogs, financeByDay)
	overview.Models = buildAnalyticsModels(tasks, createLogs, financeByModel)
	overview.Users = buildAnalyticsUsers(filter, tasks, createLogs, userByID, extras)
	overview.Failures = buildAnalyticsFailures(createLogs)
	return overview, nil
}

func analyticsActiveWindows(filter repository.AnalyticsFilter, tasks []model.Task, logs []model.ApiCallLog, endDay time.Time) (int, int, int) {
	loc := filter.Loc()
	daily := map[string]map[string]bool{}
	add := func(userID string, at time.Time) {
		if userID == "" {
			return
		}
		day := at.In(loc).Format(time.DateOnly)
		if daily[day] == nil {
			daily[day] = map[string]bool{}
		}
		daily[day][userID] = true
	}
	for _, task := range tasks {
		add(task.UserID, task.CreatedAt)
	}
	for _, logItem := range logs {
		add(logItem.UserID, logItem.CreatedAt)
	}
	countWindow := func(days int) int {
		startKey := endDay.AddDate(0, 0, -(days - 1)).Format(time.DateOnly)
		endKey := endDay.Format(time.DateOnly)
		seen := map[string]bool{}
		for day, users := range daily {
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

type analyticsFinanceAcc struct {
	settled int
	costed  int
	revenue int64
	cost    int64
}

func (a *analyticsFinanceAcc) add(order *model.BillingOrder) {
	if a == nil || order == nil {
		return
	}
	a.settled++
	a.revenue += order.ActualAmountMicrocredits
	a.cost += estimateCostMicrocredits(order)
	if order.CostPricing.Configured {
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

func summarizeAnalyticsFinance(orders []model.BillingOrder, filter repository.AnalyticsFilter) (AnalyticsFinance, map[string]AnalyticsFinance, map[string]int64) {
	loc := filter.Loc()
	overall := &analyticsFinanceAcc{}
	byModel := map[string]*analyticsFinanceAcc{}
	byDay := map[string]*analyticsFinanceAcc{}
	seen := map[string]bool{}
	for i := range orders {
		order := &orders[i]
		if order.Status != model.BillingStatusSettled || seen[order.ID] {
			continue
		}
		seen[order.ID] = true
		overall.add(order)
		modelKey := order.ModelKey + ":" + firstNonEmpty(order.Capability, "unknown")
		if byModel[modelKey] == nil {
			byModel[modelKey] = &analyticsFinanceAcc{}
		}
		byModel[modelKey].add(order)
		at := analyticsOrderTime(*order)
		if !at.IsZero() {
			day := at.In(loc).Format(time.DateOnly)
			if byDay[day] == nil {
				byDay[day] = &analyticsFinanceAcc{}
			}
			byDay[day].add(order)
		}
	}
	models := make(map[string]AnalyticsFinance, len(byModel))
	for key, acc := range byModel {
		models[key] = acc.finish()
	}
	days := make(map[string]int64, len(byDay))
	for day, acc := range byDay {
		days[day] = acc.revenue
	}
	return overall.finish(), models, days
}

func analyticsOrderTime(order model.BillingOrder) time.Time {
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

func ratioFloat(value, total int) float64 {
	if total <= 0 {
		return 0
	}
	return float64(value) / float64(total)
}

func optionalRatioFloat(value, total int) *float64 {
	if total <= 0 {
		return nil
	}
	rate := float64(value) / float64(total)
	return &rate
}

func buildAnalyticsTrend(filter repository.AnalyticsFilter, tasks []model.Task, logs []model.ApiCallLog, financeByDay map[string]int64) []AnalyticsTrendPoint {
	type bucket struct {
		tasks    int
		requests int
		success  int
		users    map[string]bool
		consumed int64
	}
	days := map[string]*bucket{}
	loc := filter.Loc()
	dayKey := func(t time.Time) string { return t.In(loc).Format(time.DateOnly) }
	getBucket := func(day string) *bucket {
		if b, ok := days[day]; ok {
			return b
		}
		b := &bucket{users: map[string]bool{}, consumed: financeByDay[day]}
		days[day] = b
		return b
	}
	for _, task := range tasks {
		b := getBucket(dayKey(task.CreatedAt))
		b.tasks++
		if task.UserID != "" {
			b.users[task.UserID] = true
		}
	}
	for _, logItem := range logs {
		b := getBucket(dayKey(logItem.CreatedAt))
		b.requests++
		if logItem.Status == model.ApiCallStatusSucceeded {
			b.success++
		}
		if logItem.UserID != "" {
			b.users[logItem.UserID] = true
		}
	}
	for day, consumed := range financeByDay {
		b := getBucket(day)
		b.consumed = consumed
	}
	// 趋势按筛选时区补齐区间内每一天，避免前端空区间误判。
	keys := make([]string, 0)
	if !filter.From.IsZero() && !filter.To.IsZero() {
		start := filter.From.In(loc)
		startDay := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
		for day := startDay; day.Before(filter.To); day = day.AddDate(0, 0, 1) {
			key := day.Format(time.DateOnly)
			getBucket(key)
			keys = append(keys, key)
		}
	} else {
		for day := range days {
			keys = append(keys, day)
		}
		sort.Strings(keys)
	}
	result := make([]AnalyticsTrendPoint, 0, len(keys))
	for _, day := range keys {
		b := days[day]
		result = append(result, AnalyticsTrendPoint{
			Day:                  day,
			Tasks:                b.tasks,
			Requests:             b.requests,
			ActiveUsers:          len(b.users),
			RequestSuccessRate:   optionalRatioFloat(b.success, b.requests),
			ConsumedMicrocredits: b.consumed,
		})
	}
	return result
}

func buildAnalyticsModels(tasks []model.Task, logs []model.ApiCallLog, financeByModel map[string]AnalyticsFinance) []AnalyticsModelRow {
	type acc struct {
		row       AnalyticsModelRow
		users     map[string]bool
		taskOK    int
		reqOK     int
		durations []int64
	}
	items := map[string]*acc{}
	keyOf := func(modelName, capability string) string {
		if capability == "" {
			capability = "unknown"
		}
		return modelName + ":" + capability
	}
	getAcc := func(modelName, capability string) *acc {
		key := keyOf(modelName, capability)
		if a, ok := items[key]; ok {
			return a
		}
		a := &acc{row: AnalyticsModelRow{Model: firstNonEmpty(modelName, "未识别模型"), Capability: capability}, users: map[string]bool{}}
		items[key] = a
		return a
	}
	for _, task := range tasks {
		row := getAcc(task.Model, capabilityFromTaskTypeLocal(task.Type))
		row.row.Tasks++
		if task.Status == model.TaskStatusSucceeded {
			row.taskOK++
		}
		if task.UserID != "" {
			row.users[task.UserID] = true
		}
	}
	for _, logItem := range logs {
		row := getAcc(logItem.Model, logItem.Capability)
		row.row.Requests++
		if logItem.Status == model.ApiCallStatusSucceeded {
			row.reqOK++
		}
		if logItem.UserID != "" {
			row.users[logItem.UserID] = true
		}
		row.durations = append(row.durations, logItem.DurationMs)
		if logItem.UsageAvailable {
			row.row.UsageAvailable = true
			row.row.InputTokens += logItem.InputTokens
			row.row.OutputTokens += logItem.OutputTokens
			row.row.CachedTokens += logItem.CachedTokens
		}
		row.row.MediaCount += logItem.MediaCount
		row.row.VideoSeconds += logItem.VideoSeconds
	}
	result := make([]AnalyticsModelRow, 0, len(items))
	for key, a := range items {
		a.row.UniqueUsers = len(a.users)
		a.row.TaskSuccessRate = optionalRatioFloat(a.taskOK, a.row.Tasks)
		a.row.RequestSuccessRate = optionalRatioFloat(a.reqOK, a.row.Requests)
		a.row.P50DurationMs = percentile(a.durations, 0.5)
		a.row.P95DurationMs = percentile(a.durations, 0.95)
		a.row.Finance = financeByModel[key]
		result = append(result, a.row)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Requests == result[j].Requests {
			return result[i].Model < result[j].Model
		}
		return result[i].Requests > result[j].Requests
	})
	return result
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

func buildAnalyticsUsers(filter repository.AnalyticsFilter, tasks []model.Task, logs []model.ApiCallLog, userByID map[string]model.User, extras map[string]repository.AnalyticsUserExtra) []AnalyticsUserRow {
	type acc struct {
		row    AnalyticsUserRow
		days   map[string]bool
		models map[string]int
	}
	items := map[string]*acc{}
	loc := filter.Loc()
	getAcc := func(userID string) *acc {
		if a, ok := items[userID]; ok {
			return a
		}
		name := userID
		if user, ok := userByID[userID]; ok && strings.TrimSpace(user.Username) != "" {
			name = user.Username
		}
		a := &acc{row: AnalyticsUserRow{UserID: userID, Name: name}, days: map[string]bool{}, models: map[string]int{}}
		items[userID] = a
		return a
	}
	for _, task := range tasks {
		if task.UserID == "" {
			continue
		}
		a := getAcc(task.UserID)
		a.row.Tasks++
		a.days[task.CreatedAt.In(loc).Format(time.DateOnly)] = true
		if task.Model != "" {
			a.models[task.Model]++
		}
	}
	for _, logItem := range logs {
		if logItem.UserID == "" {
			continue
		}
		a := getAcc(logItem.UserID)
		a.days[logItem.CreatedAt.In(loc).Format(time.DateOnly)] = true
		if logItem.Model != "" {
			a.models[logItem.Model]++
		}
	}
	for userID := range items {
		if extra, ok := extras[userID]; ok {
			items[userID].row.AgentMessages = extra.AgentMessages
			items[userID].row.CanvasDays = extra.CanvasDays
			items[userID].row.Assets = int(extra.Assets)
			items[userID].row.Resources = int(extra.Resources)
		}
	}
	result := make([]AnalyticsUserRow, 0, len(items))
	for _, a := range items {
		a.row.ActiveDays = len(a.days)
		bestModel, bestCount := "", 0
		for modelName, count := range a.models {
			if count > bestCount || (count == bestCount && modelName < bestModel) {
				bestModel, bestCount = modelName, count
			}
		}
		a.row.CommonModel = bestModel
		result = append(result, a.row)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Tasks == result[j].Tasks {
			return result[i].Name < result[j].Name
		}
		return result[i].Tasks > result[j].Tasks
	})
	return result
}

func buildAnalyticsFailures(logs []model.ApiCallLog) []AnalyticsFailureRow {
	items := map[string]*AnalyticsFailureRow{}
	for _, logItem := range logs {
		if logItem.RequestKind != "" && logItem.RequestKind != model.ApiCallRequestKindCreate {
			continue
		}
		if logItem.Status != model.ApiCallStatusFailed && strings.TrimSpace(logItem.Error) == "" {
			continue
		}
		errType := classifyAPICallError(logItem)
		key := errType + ":" + logItem.Model
		row, ok := items[key]
		if !ok {
			row = &AnalyticsFailureRow{Type: errType, Model: firstNonEmpty(logItem.Model, "未识别模型")}
			items[key] = row
		}
		row.Count++
		if row.LastSeenAt.IsZero() || !logItem.CreatedAt.Before(row.LastSeenAt) {
			row.LastError = firstNonEmpty(logItem.Error, logItem.ErrorCode)
			row.LastSeenAt = logItem.CreatedAt
		}
	}
	result := make([]AnalyticsFailureRow, 0, len(items))
	for _, row := range items {
		result = append(result, *row)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Count == result[j].Count {
			return result[i].LastSeenAt.After(result[j].LastSeenAt)
		}
		return result[i].Count > result[j].Count
	})
	return result
}

func classifyAPICallError(logItem model.ApiCallLog) string {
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

// AdminAnalyticsCSV 导出运营总览明细 CSV。
func AdminAnalyticsCSV(actor model.AuthUser, query Query) ([]byte, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	filter := NormalizeFilter(query)
	logs, err := repository.AnalyticsAPICallLogs(filter)
	if err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	buffer.WriteString("\xEF\xBB\xBF")
	writer := csv.NewWriter(&buffer)
	_ = writer.Write(httpx.SafeCSVRow([]string{"时间", "用户ID", "渠道ID", "任务ID", "能力", "请求阶段", "模型", "状态", "状态码", "耗时毫秒", "输入Token", "输出Token", "缓存Token", "媒体数量", "视频秒数", "错误类型"}))
	loc := filter.Loc()
	for _, logItem := range logs {
		inputTokens, outputTokens, cachedTokens := "", "", ""
		if logItem.UsageAvailable {
			inputTokens = strconv.FormatInt(logItem.InputTokens, 10)
			outputTokens = strconv.FormatInt(logItem.OutputTokens, 10)
			cachedTokens = strconv.FormatInt(logItem.CachedTokens, 10)
		}
		errType := ""
		if logItem.Status == model.ApiCallStatusFailed {
			errType = classifyAPICallError(logItem)
		}
		_ = writer.Write(httpx.SafeCSVRow([]string{
			logItem.CreatedAt.In(loc).Format(time.RFC3339), logItem.UserID, logItem.ChannelID, logItem.TaskID, logItem.Capability,
			model.APICallRequestKindLabel(logItem.RequestKind), logItem.Model, string(logItem.Status), strconv.Itoa(logItem.StatusCode),
			strconv.FormatInt(logItem.DurationMs, 10), inputTokens, outputTokens, cachedTokens, strconv.Itoa(logItem.MediaCount),
			strconv.Itoa(logItem.VideoSeconds), errType,
		}))
	}
	writer.Flush()
	return buffer.Bytes(), writer.Error()
}
