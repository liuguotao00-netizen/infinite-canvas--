package analytics

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	usersdto "mfncanvas/internal/modules/users/dto"

	generationdto "mfncanvas/internal/modules/generation/dto"

	"bytes"
	"encoding/csv"
	"errors"
	"io"
	logsdto "mfncanvas/internal/modules/logs/dto"
	"mfncanvas/internal/platform/httpx"
	"sort"
	"strconv"
	"time"
)

// analyticsOverviewBatchSize 控制运营总览每批读取的明细条数；流式累积避免全量载入 366 天数据。
const analyticsOverviewBatchSize = 500

// sortStringsCopy 返回稳定排序的副本，保证用户/额外指标查询顺序确定。
func sortStringsCopy(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

// AdminAnalytics 运营总览：基于 api_call_logs（create 根日志）、tasks 与已结算账单分页流式聚合。
type Service struct {
	Tasks             func(logsdto.AnalyticsFilter, time.Time, string, int) ([]generationdto.TaskMetric, error)
	Calls             func(logsdto.AnalyticsFilter, time.Time, string, int) ([]logsdto.CallMetric, error)
	Export            func(logsdto.AnalyticsFilter, time.Time, string, int) ([]logsdto.CallMetric, error)
	Orders            func(logsdto.AnalyticsFilter, string, string, int) ([]billingdto.OrderMetric, error)
	Balance, Queued   func() (int64, error)
	Names             func([]string) ([]usersdto.Name, error)
	Messages          func([]string, time.Time, time.Time, string) (map[string]int64, error)
	Days              func([]string, time.Time, time.Time, *time.Location) (map[string]int64, error)
	Assets, Resources func([]string, time.Time, time.Time) (map[string]int64, error)
}

func (a Service) AdminAnalytics(actor usersdto.Actor, query Query) (*AnalyticsOverview, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	filter := NormalizeFilter(query)
	acc := newAnalyticsAccumulator(filter)

	// 1) 任务明细分页聚合（(created_at,id) keyset）
	var taskAt time.Time
	taskAfterID := ""
	for {
		tasks, err := a.Tasks(filter, taskAt, taskAfterID, analyticsOverviewBatchSize)
		if err != nil {
			return nil, err
		}
		if len(tasks) == 0 {
			break
		}
		for _, task := range tasks {
			acc.addTask(task)
		}
		last := tasks[len(tasks)-1]
		taskAt, taskAfterID = last.CreatedAt, last.ID
		if len(tasks) < analyticsOverviewBatchSize {
			break
		}
	}

	// 2) create 根日志分页聚合（SQL 侧已过滤 request_kind，避免读取 poll/download 附属记录）
	var callAt time.Time
	callAfterID := ""
	for {
		logs, err := a.Calls(filter, callAt, callAfterID, analyticsOverviewBatchSize)
		if err != nil {
			return nil, err
		}
		if len(logs) == 0 {
			break
		}
		for _, logItem := range logs {
			acc.addCreateLog(logItem)
		}
		last := logs[len(logs)-1]
		callAt, callAfterID = last.CreatedAt, last.ID
		if len(logs) < analyticsOverviewBatchSize {
			break
		}
	}

	// 3) 已结算账单分页聚合（SQL 侧已下推时间与条件过滤）
	orderAfterAt := ""
	orderAfterID := ""
	for {
		orders, err := a.Orders(filter, orderAfterAt, orderAfterID, analyticsOverviewBatchSize)
		if err != nil {
			return nil, err
		}
		if len(orders) == 0 {
			break
		}
		for _, order := range orders {
			acc.addBillingOrder(order)
		}
		last := orders[len(orders)-1]
		orderAfterAt, orderAfterID = last.CreatedAt, last.ID
		if len(orders) < analyticsOverviewBatchSize {
			break
		}
	}

	totalBalance, err := a.Balance()
	if err != nil {
		return nil, err
	}
	queued, err := a.Queued()
	if err != nil {
		return nil, err
	}
	// 先按活跃集合拉取用户资料与扩展指标，再生成最终 DTO。
	userIDs := make([]string, 0, len(acc.activeUsers))
	for id := range acc.activeUsers {
		userIDs = append(userIDs, id)
	}
	userIDs = sortStringsCopy(userIDs)
	var users []usersdto.Name
	if a.Names != nil && len(userIDs) > 0 {
		users, err = a.Names(userIDs)
		if err != nil {
			return nil, err
		}
	}
	userByID := make(map[string]usersdto.Name, len(users))
	for _, user := range users {
		userByID[user.ID] = user
	}
	extras, extrasStatus := a.AnalyticsUserExtras(filter, userIDs)
	return acc.buildOverview(filter, userByID, extras, extrasStatus, queued, totalBalance), nil
}

// analyticsCSVBatchSize 控制运营分析 CSV 每批读取的日志条数；批量拉取避免全量加载导致内存峰值。
const analyticsCSVBatchSize = 500

// WriteAdminAnalyticsCSV 按 (created_at,id) keyset 流式写出运营分析 CSV。
func (a Service) WriteAdminAnalyticsCSV(w io.Writer, actor usersdto.Actor, query Query) error {
	if err := requireAdminAuth(actor); err != nil {
		return err
	}
	filter := NormalizeFilter(query)
	if _, err := w.Write([]byte("\xEF\xBB\xBF")); err != nil {
		return err
	}
	writer := csv.NewWriter(w)
	if err := writer.Write(httpx.SafeCSVRow([]string{"时间", "用户ID", "渠道ID", "任务ID", "能力", "请求阶段", "模型", "状态", "状态码", "耗时毫秒", "输入Token", "输出Token", "缓存Token", "媒体数量", "视频秒数", "错误类型"})); err != nil {
		return err
	}
	loc := filter.Loc()
	var afterAt time.Time
	afterID := ""
	for {
		logs, err := a.Export(filter, afterAt, afterID, analyticsCSVBatchSize)
		if err != nil {
			return err
		}
		if len(logs) == 0 {
			break
		}
		for _, logItem := range logs {
			inputTokens, outputTokens, cachedTokens := "", "", ""
			if logItem.UsageAvailable {
				inputTokens = strconv.FormatInt(logItem.InputTokens, 10)
				outputTokens = strconv.FormatInt(logItem.OutputTokens, 10)
				cachedTokens = strconv.FormatInt(logItem.CachedTokens, 10)
			}
			errType := ""
			if logItem.Status == "failed" {
				errType = classifyAPICallError(logItem)
			}
			if err := writer.Write(httpx.SafeCSVRow([]string{
				logItem.CreatedAt.In(loc).Format(time.RFC3339), logItem.UserID, logItem.ChannelID, logItem.TaskID, logItem.Capability,
				logItem.KindLabel, logItem.Model, string(logItem.Status), strconv.Itoa(logItem.StatusCode),
				strconv.FormatInt(logItem.DurationMs, 10), inputTokens, outputTokens, cachedTokens, strconv.Itoa(logItem.MediaCount),
				strconv.Itoa(logItem.VideoSeconds), errType,
			})); err != nil {
				return err
			}
		}
		last := logs[len(logs)-1]
		afterAt, afterID = last.CreatedAt, last.ID
		if len(logs) < analyticsCSVBatchSize {
			break
		}
	}
	writer.Flush()
	return writer.Error()
}

// AdminAnalyticsCSV 导出运营总览明细 CSV（兼容返回 []byte 的调用方）。
func (a Service) AdminAnalyticsCSV(actor usersdto.Actor, query Query) ([]byte, error) {
	if actor.Role != "admin" {
		return nil, errors.New("权限不足")
	}
	var buffer bytes.Buffer
	if err := a.WriteAdminAnalyticsCSV(&buffer, actor, query); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}
