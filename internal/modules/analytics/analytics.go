package analytics

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	usersdto "mfncanvas/internal/modules/users/dto"

	generationdto "mfncanvas/internal/modules/generation/dto"

	"context"
	"encoding/csv"
	"io"
	logsdto "mfncanvas/internal/modules/logs/dto"
	"mfncanvas/internal/platform/httpx"
	"sort"
	"strconv"
	"strings"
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
	Tasks                   func(context.Context, logsdto.AnalyticsFilter, time.Time, string, int) ([]generationdto.TaskMetric, error)
	Calls                   func(context.Context, logsdto.AnalyticsFilter, time.Time, string, int) ([]logsdto.CallMetric, error)
	Export                  func(context.Context, logsdto.AnalyticsFilter, time.Time, string, int) ([]logsdto.CallMetric, error)
	Orders                  func(context.Context, logsdto.AnalyticsFilter, string, string, int) ([]billingdto.OrderMetric, error)
	Balance, Queued         func(context.Context) (int64, error)
	Names                   func(context.Context, []string) ([]usersdto.Name, error)
	Messages                func(context.Context, []string, time.Time, time.Time, string) (map[string]int64, error)
	Days                    func(context.Context, []string, time.Time, time.Time, *time.Location) (map[string]int64, error)
	Assets, Resources       func(context.Context, []string, time.Time, time.Time) (map[string]int64, error)
	ModelPerformance        func(context.Context, logsdto.ModelPerformanceFilter) (*logsdto.ModelPerformanceRawAggregate, error)
	ModelPerformanceCredits func(context.Context, billingdto.ModelPerformanceCreditsFilter) (*billingdto.ModelPerformanceCreditsAggregate, error)
	ChannelNames            func(context.Context, []string) (map[string]string, error)
	Now                     func() time.Time
}

func (a Service) AdminAnalytics(ctx context.Context, actor usersdto.Actor, query Query) (*AnalyticsOverview, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	filter := NormalizeFilter(query)
	acc := newAnalyticsAccumulator(filter)

	// 1) 任务明细分页聚合（(created_at,id) keyset）
	var taskAt time.Time
	taskAfterID := ""
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		tasks, err := a.Tasks(ctx, filter, taskAt, taskAfterID, analyticsOverviewBatchSize)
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
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		logs, err := a.Calls(ctx, filter, callAt, callAfterID, analyticsOverviewBatchSize)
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
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		orders, err := a.Orders(ctx, filter, orderAfterAt, orderAfterID, analyticsOverviewBatchSize)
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

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	totalBalance, err := a.Balance(ctx)
	if err != nil {
		return nil, err
	}
	queued, err := a.Queued(ctx)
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
		users, err = a.Names(ctx, userIDs)
		if err != nil {
			return nil, err
		}
	}
	userByID := make(map[string]usersdto.Name, len(users))
	for _, user := range users {
		userByID[user.ID] = user
	}
	extras, extrasStatus := a.AnalyticsUserExtras(ctx, filter, userIDs)
	return acc.buildOverview(filter, userByID, extras, extrasStatus, queued, totalBalance), nil
}

// analyticsCSVBatchSize 控制运营分析 CSV 每批读取的日志条数；批量拉取避免全量加载导致内存峰值。
const analyticsCSVBatchSize = 500

// analyticsCSVMaxRows 是单次导出行数上限，防止管理员导出拖垮数据库与连接；超限时在文件末尾追加提示行。
const analyticsCSVMaxRows = 200000

func analyticsCSVHeader() []string {
	return []string{"时间", "用户ID", "渠道ID", "任务ID", "能力", "请求阶段", "模型", "状态", "状态码", "耗时毫秒", "输入Token", "输出Token", "缓存Token", "媒体数量", "视频秒数", "错误类型"}
}

// WriteAdminAnalyticsCSV 按 (created_at,id) keyset 流式写出运营分析 CSV。
// 权限校验与首批查询都成功后才调用 beforeWrite（调用方在此设置下载响应头）并写出 BOM/表头；
// 因此首字节前的失败仍可返回标准 JSON 错误信封，流式开始后的失败只返回错误由调用方记日志。
func (a Service) WriteAdminAnalyticsCSV(ctx context.Context, w io.Writer, actor usersdto.Actor, query Query, beforeWrite func()) error {
	if err := requireAdminAuth(actor); err != nil {
		return err
	}
	filter := NormalizeFilter(query)
	fetchPage := a.Export
	if fetchPage == nil {
		fetchPage = a.Calls
	}
	logs, err := fetchPage(ctx, filter, time.Time{}, "", analyticsCSVBatchSize)
	if err != nil {
		return err
	}
	if beforeWrite != nil {
		beforeWrite()
	}
	if _, err := w.Write([]byte("\xEF\xBB\xBF")); err != nil {
		return err
	}
	writer := csv.NewWriter(w)
	if err := writer.Write(httpx.SafeCSVRow(analyticsCSVHeader())); err != nil {
		return err
	}
	loc := filter.Loc()
	written := 0
	for len(logs) > 0 {
		for _, logItem := range logs {
			// 与运营总览页口径对齐：仅导出 create 根日志，跳过 poll/download/upload/cancel 等附属记录。
			if kind := strings.TrimSpace(logItem.RequestKind); kind != "" && kind != logsdto.ApiCallRequestKindCreate {
				continue
			}
			if written >= analyticsCSVMaxRows {
				_ = writer.Write(httpx.SafeCSVRow([]string{"已达到单次导出行数上限 " + strconv.Itoa(analyticsCSVMaxRows) + "，请缩小时间范围后分批导出"}))
				writer.Flush()
				return writer.Error()
			}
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
			written++
		}
		if len(logs) < analyticsCSVBatchSize {
			break
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		last := logs[len(logs)-1]
		if logs, err = fetchPage(ctx, filter, last.CreatedAt, last.ID, analyticsCSVBatchSize); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}
