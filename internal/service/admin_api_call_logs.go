package service

import (
	"bytes"
	"encoding/csv"
	"mfncanvas/internal/httpx"
	"mfncanvas/internal/service/analytics"
	"mfncanvas/internal/service/audit"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type APICallLogQuery struct {
	AnalyticsQuery analytics.Query
	RecordType     string
	Keyword        string
	Status         string
	IDs            []string
	Page           int
	PageSize       int
}

type APICallLogPage struct {
	Logs     []model.ApiCallLog `json:"logs"`
	Total    int64              `json:"total"`
	Page     int                `json:"page"`
	PageSize int                `json:"pageSize"`
}

func normalizeAPICallRecordType(value string) (string, error) {
	recordType := strings.TrimSpace(value)
	if recordType == "" {
		recordType = "request"
	}
	if recordType != "request" && recordType != "download" && recordType != "all" {
		return "", BadAuthRequest("请求明细类型无效")
	}
	return recordType, nil
}

// AdminAPICallLogs 分页查询请求明细。
func AdminAPICallLogs(actor model.AuthUser, query APICallLogQuery) (*APICallLogPage, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	recordType, err := normalizeAPICallRecordType(query.RecordType)
	if err != nil {
		return nil, err
	}
	page := query.Page
	if page <= 0 {
		page = 1
	}
	pageSize := query.PageSize
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}
	logs, total, err := repository.QueryAPICallLogs(repository.APICallLogFilter{
		AnalyticsFilter: analytics.NormalizeFilter(query.AnalyticsQuery),
		RecordType:      recordType,
		Keyword:         query.Keyword,
		Status:          strings.TrimSpace(query.Status),
		Page:            page,
		Limit:           pageSize,
	})
	if err != nil {
		return nil, err
	}
	if err := decorateAPICallLogs(logs); err != nil {
		return nil, err
	}
	for i := range logs {
		logs[i].RequestBody = ""
		logs[i].ResponseBody = ""
	}
	return &APICallLogPage{Logs: logs, Total: total, Page: page, PageSize: pageSize}, nil
}

// AdminAPICallLog 请求明细详情（含原始报文与生成内容）。
func AdminAPICallLog(actor model.AuthUser, id string) (*model.ApiCallLog, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	logItem, err := repository.APICallLog(strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if logItem == nil {
		return nil, BadAuthRequest("请求日志不存在")
	}
	logs := []model.ApiCallLog{*logItem}
	if err := decorateAPICallLogs(logs); err != nil {
		return nil, err
	}
	decorateAPILogGeneration(&logs[0])
	return &logs[0], nil
}

// AdminAPICallLogMediaResource 校验管理员与归属，返回日志对应结果媒体资源。
func AdminAPICallLogMediaResource(actor model.AuthUser, logID string) (*model.Resource, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	logItem, err := repository.APICallLog(strings.TrimSpace(logID))
	if err != nil {
		return nil, err
	}
	if logItem == nil {
		return nil, BadAuthRequest("请求日志不存在")
	}
	if logItem.TaskID == "" || (logItem.Capability != "image" && logItem.Capability != "video" && logItem.Capability != "audio") {
		return nil, BadAuthRequest("该请求没有可预览媒体")
	}
	task, err := repository.GetTask(logItem.TaskID)
	if err != nil {
		return nil, err
	}
	if task == nil || task.UserID != logItem.UserID {
		return nil, BadAuthRequest("请求与媒体归属不一致")
	}
	previewURL, _ := taskMediaPreview(*task)
	resourceID := resourceIDFromPreviewURL(previewURL)
	if resourceID == "" {
		return nil, BadAuthRequest("该请求没有已持久化媒体")
	}
	resource, err := repository.GetResourceForUser(logItem.UserID, resourceID)
	if err != nil {
		return nil, err
	}
	return &resource, nil
}

// AdminAPICallLogsCSV 导出当前筛选（或选中）的请求明细 CSV。
func AdminAPICallLogsCSV(actor model.AuthUser, query APICallLogQuery) ([]byte, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	recordType, err := normalizeAPICallRecordType(query.RecordType)
	if err != nil {
		return nil, err
	}
	ids := uniqueStrings(query.IDs)
	if len(query.IDs) > 0 && len(ids) == 0 {
		return nil, BadAuthRequest("请选择要导出的请求明细")
	}
	if len(ids) > 200 {
		return nil, BadAuthRequest("单次最多导出 200 条已选请求明细")
	}
	logs, err := repository.ExportAPICallLogs(repository.APICallLogFilter{
		AnalyticsFilter: analytics.NormalizeFilter(query.AnalyticsQuery),
		RecordType:      recordType,
		Keyword:         query.Keyword,
		Status:          strings.TrimSpace(query.Status),
		IDs:             ids,
	}, 10_000)
	if err != nil {
		return nil, err
	}
	decorateAPICallLogSummaries(logs)
	return encodeAPICallLogsCSV(logs), nil
}

func encodeAPICallLogsCSV(logs []model.ApiCallLog) []byte {
	var buffer bytes.Buffer
	buffer.WriteString("\xEF\xBB\xBF")
	writer := csv.NewWriter(&buffer)
	_ = writer.Write(httpx.SafeCSVRow([]string{"时间", "用户", "用户账号", "渠道", "模型", "能力", "类型", "状态", "状态码", "轮询次数", "耗时毫秒", "输入Token", "输出Token", "缓存Token", "预授权(微积分)", "实收(微积分)", "账务状态", "错误码", "错误", "任务ID", "供应商任务ID", "请求方法", "请求路径"}))
	for _, logItem := range logs {
		reserved, settled, billingStatus := "", "", ""
		if logItem.BillingAvailable {
			reserved = strconv.FormatInt(logItem.BillingReservedAmount, 10)
			billingStatus = logItem.BillingStatus
			if logItem.BillingSettledAmount != nil {
				settled = strconv.FormatInt(*logItem.BillingSettledAmount, 10)
			}
		}
		inputTokens, outputTokens, cachedTokens := "", "", ""
		if logItem.UsageAvailable {
			inputTokens = strconv.FormatInt(logItem.InputTokens, 10)
			outputTokens = strconv.FormatInt(logItem.OutputTokens, 10)
			cachedTokens = strconv.FormatInt(logItem.CachedTokens, 10)
		}
		createdAt := logItem.StartedAt
		if createdAt.IsZero() {
			createdAt = logItem.CreatedAt
		}
		_ = writer.Write(httpx.SafeCSVRow([]string{
			createdAt.Format(time.RFC3339), logItem.UserDisplayName, logItem.UserAccount, logItem.ChannelName, logItem.Model, logItem.Capability,
			model.APICallRequestKindLabel(logItem.RequestKind), string(logItem.Status), strconv.Itoa(logItem.StatusCode), strconv.Itoa(logItem.PollCount),
			strconv.FormatInt(logItem.DurationMs, 10), inputTokens, outputTokens, cachedTokens, reserved, settled, billingStatus,
			logItem.ErrorCode, logItem.Error, logItem.TaskID, logItem.ProviderRequestID, logItem.Method, logItem.Path,
		}))
	}
	writer.Flush()
	return buffer.Bytes()
}

// AdminDeleteAPICallLogs 手动按天清理旧请求日志。
func AdminDeleteAPICallLogs(actor model.AuthUser, days int) (int, error) {
	if err := requireAdminAuth(actor); err != nil {
		return 0, err
	}
	if days <= 0 {
		return 0, BadAuthRequest("清理天数必须大于 0")
	}
	removed, err := DeleteAPICallLogsOlderThan(days)
	if err != nil {
		return 0, err
	}
	_ = audit.AppendAdminAudit(actor.ID, "api_log.cleanup", "api_call_log", "", "手动清理请求明细", map[string]any{"days": days, "removed": removed})
	return removed, nil
}

func uniqueStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}
