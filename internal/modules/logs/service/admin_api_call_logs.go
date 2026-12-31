package service

import (
	logsdto "mfncanvas/internal/modules/logs/dto"
	"mfncanvas/internal/platform/kernel"

	"bytes"
	"encoding/csv"

	"mfncanvas/internal/platform/httpx"
	"strconv"
	"strings"
	"time"
)

type APICallLogPage struct {
	Logs     []logsdto.APICallLogView `json:"logs"`
	Total    int64                    `json:"total"`
	Page     int                      `json:"page"`
	PageSize int                      `json:"pageSize"`
}

func NormalizeAPICallRecordType(value string) (string, error) {
	recordType := strings.TrimSpace(value)
	if recordType == "" {
		recordType = "request"
	}
	if recordType != "request" && recordType != "download" && recordType != "all" {
		return "", kernel.BadRequest("请求明细类型无效")
	}
	return recordType, nil
}

func EncodeAPICallLogsCSV(logs []logsdto.APICallLogView) []byte {
	var buffer bytes.Buffer
	buffer.WriteString("\xEF\xBB\xBF")
	writer := csv.NewWriter(&buffer)
	_ = writer.Write(httpx.SafeCSVRow([]string{"时间", "用户", "用户账号", "渠道", "模型", "能力", "类型", "状态", "状态码", "轮询次数", "耗时毫秒", "输入Token", "输出Token", "缓存Token", "预授权(微积分)", "实收(微积分)", "账务状态", "错误码", "错误", "任务ID", "供应商任务ID", "请求方法", "请求路径", "渠道密钥", "首字延迟毫秒"}))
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
		firstTokenMs := ""
		if logItem.FirstTokenMs > 0 {
			firstTokenMs = strconv.FormatInt(logItem.FirstTokenMs, 10)
		}
		createdAt := logItem.StartedAt
		if createdAt.IsZero() {
			createdAt = logItem.CreatedAt
		}
		_ = writer.Write(httpx.SafeCSVRow([]string{
			createdAt.Format(time.RFC3339), logItem.UserDisplayName, logItem.UserAccount, logItem.ChannelName, logItem.Model, logItem.Capability,
			logsdto.APICallRequestKindLabel(logItem.RequestKind), string(logItem.Status), strconv.Itoa(logItem.StatusCode), strconv.Itoa(logItem.PollCount),
			strconv.FormatInt(logItem.DurationMs, 10), inputTokens, outputTokens, cachedTokens, reserved, settled, billingStatus,
			logItem.ErrorCode, logItem.Error, logItem.TaskID, logItem.ProviderRequestID, logItem.Method, logItem.Path,
			logItem.ChannelKeyMasked, firstTokenMs,
		}))
	}
	writer.Flush()
	return buffer.Bytes()
}

func UniqueStrings(values []string) []string {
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
