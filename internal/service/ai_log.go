package service

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/robfig/cron/v3"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const (
	aiLogRequestTextLimit = 256 * 1024
	aiLogErrorTextLimit   = 16 * 1024
	defaultAILogCron      = "0 3 * * *"
	defaultAILogRetention = 14
)

var (
	htmlTagPattern        = regexp.MustCompile(`(?s)<[^>]+>`)
	whitespacePattern     = regexp.MustCompile(`\s+`)
	longDataURLPattern    = regexp.MustCompile(`data:image/[a-zA-Z0-9.+-]+;base64,[A-Za-z0-9+/=\r\n]{512,}`)
	longBase64TextPattern = regexp.MustCompile(`"[A-Za-z0-9+/=]{512,}"`)

	aiLogCleanupCron *cron.Cron
	aiLogCleanupOnce sync.Once
	aiLogCleanupMu   sync.Mutex
)

type AICallLogInput struct {
	BillingOrderID  string  `json:"billingOrderId"`
	Capability      string  `json:"capability"`
	UserID          string  `json:"userId"`
	UserDisplayName string  `json:"userDisplayName"`
	Endpoint        string  `json:"endpoint"`
	Method          string  `json:"method"`
	Model           string  `json:"model"`
	ChannelID       string  `json:"channelId"`
	ChannelName     string  `json:"channelName"`
	RequestKind     string  `json:"requestKind"`
	StatusCode      int     `json:"statusCode"`
	DurationMs      int64   `json:"durationMs"`
	Credits         float64 `json:"credits"`
	RequestBody     string  `json:"requestBody"`
	ResponseBody    string  `json:"responseBody"`
	Error           string  `json:"error"`
	OutcomeKnown    bool    `json:"-"`
	TaskID          string  `json:"taskId"`
	// Billable 非空时覆盖 providerRequestIsBillable 的推导。
	Billable *bool `json:"-"`
}

// EmitAICallLog 统一出站调用日志入口：用 ctx 中的任务/用户/渠道归属补全字段，再走 SaveAICallLog。
func EmitAICallLog(ctx context.Context, record AICallLogInput) {
	meta := aiLogMetaFromContext(ctx)
	if record.UserID == "" {
		record.UserID = meta.UserID
	}
	if record.UserDisplayName == "" {
		record.UserDisplayName = meta.UserDisplayName
	}
	if record.TaskID == "" {
		record.TaskID = meta.TaskID
	}
	if record.BillingOrderID == "" {
		record.BillingOrderID = meta.BillingOrderID
	}
	if record.ChannelID == "" {
		record.ChannelID = meta.ChannelID
	}
	if record.ChannelName == "" {
		record.ChannelName = meta.ChannelName
	}
	if record.Model == "" {
		record.Model = meta.Model
	}
	if record.Capability == "" {
		record.Capability = meta.Capability
	}
	if record.Credits <= 0 {
		record.Credits = meta.Credits
	}
	if strings.TrimSpace(record.RequestKind) == "" {
		record.RequestKind = providerRequestKindFromContext(ctx)
	}
	SaveAICallLog(record)
}

// EmitWorkflowAICallLog 把工作流/代理等非出站层的调用日志收敛到统一入口（缺 ctx 元信息时用显式字段）。
func EmitWorkflowAICallLog(ctx context.Context, record AICallLogInput) {
	if record.Billable == nil {
		billable := false
		record.Billable = &billable
	}
	EmitAICallLog(ctx, record)
}

// SaveAICallLog 是唯一写入口；出站层通过 EmitAICallLog 带入上下文后调用这里。
func SaveAICallLog(input AICallLogInput) {
	responseBody := normalizeAICallResponseLog(input.ResponseBody, input.Error)
	failed := strings.TrimSpace(input.Error) != "" || (input.StatusCode > 0 && input.StatusCode >= 400)
	failure := &failed
	if input.OutcomeKnown {
		failure = nil
	}
	errorText := normalizeAICallErrorLog(input.Error, input.ResponseBody, failure)
	if failure != nil {
		failed = *failure
	}
	status := model.AICallStatusSucceeded
	if failed {
		status = model.AICallStatusFailed
	}
	requestKind := strings.TrimSpace(input.RequestKind)
	if requestKind == "" {
		requestKind = model.AICallRequestKindCreate
	}
	capability := strings.TrimSpace(input.Capability)
	if capability == "" && strings.Contains(input.Endpoint, "/videos") {
		capability = "video"
	}
	billable := providerRequestIsBillable(input.Method, requestKind)
	if input.Billable != nil {
		billable = *input.Billable
	}
	item := model.AICallLog{
		ID:              uuid.NewString(),
		BillingOrderID:  strings.TrimSpace(input.BillingOrderID),
		UserID:          strings.TrimSpace(input.UserID),
		UserDisplayName: strings.TrimSpace(input.UserDisplayName),
		Endpoint:        strings.TrimSpace(input.Endpoint),
		Method:          strings.TrimSpace(input.Method),
		Model:           strings.TrimSpace(input.Model),
		ChannelID:       strings.TrimSpace(input.ChannelID),
		ChannelName:     strings.TrimSpace(input.ChannelName),
		RequestKind:     requestKind,
		Status:          status,
		StatusCode:      input.StatusCode,
		Failed:          failed,
		DurationMs:      input.DurationMs,
		Credits:         normalizeCredits(input.Credits),
		Capability:      capability,
		TaskID:          strings.TrimSpace(input.TaskID),
		Billable:        billable,
		RequestBody:     truncateLogText(input.RequestBody, aiLogRequestTextLimit),
		ResponseBody:    responseBody,
		Error:           truncateLogText(errorText, aiLogErrorTextLimit),
		CreatedAt:       now(),
	}
	EnrichAICallLog(&item, []byte(input.ResponseBody), capability)
	if item.UserID != "" {
		policy := requireRuntimePolicy()
		count, countErr := repository.CountAICallLogsByUser(item.UserID)
		if countErr == nil && policy.Resource.APICallLogCount > 0 && count >= policy.Resource.APICallLogCount {
			return
		}
	}
	if err := repository.SaveAICallLog(item); err != nil {
		log.Printf("write ai call log failed err=%v", err)
	}
}

func ListAICallLogs(q model.Query) (model.AICallLogList, error) {
	items, total, err := repository.ListAICallLogs(q)
	if err != nil {
		return model.AICallLogList{}, err
	}
	if items == nil {
		items = []model.AICallLog{}
	}
	for i := range items {
		failed := items[i].Failed
		items[i].ResponseBody = normalizeAICallResponseLog(items[i].ResponseBody, items[i].Error)
		items[i].Error = normalizeAICallErrorLog(items[i].Error, items[i].ResponseBody, nil)
		items[i].Failed = failed
	}
	return model.AICallLogList{Items: items, Total: int(total)}, nil
}

func DeleteAICallLogsOlderThan(days int) (int, error) {
	if days <= 0 {
		days = 7
	}
	cutoff := time.Now().AddDate(0, 0, -days).Format(time.RFC3339)
	return repository.DeleteAICallLogsBefore(cutoff)
}

func StartAILogCleanupScheduler() {
	aiLogCleanupOnce.Do(func() {
		aiLogCleanupCron = cron.New()
		aiLogCleanupCron.Start()
	})
	RefreshAILogCleanupScheduler()
}

func RefreshAILogCleanupScheduler() {
	aiLogCleanupMu.Lock()
	defer aiLogCleanupMu.Unlock()
	if aiLogCleanupCron == nil {
		return
	}
	for _, entry := range aiLogCleanupCron.Entries() {
		aiLogCleanupCron.Remove(entry.ID)
	}
	settings, err := repository.GetSettings()
	if err != nil {
		log.Printf("load ai log cleanup setting failed err=%v", err)
		return
	}
	setting := normalizeAILogCleanupSetting(settings.Private.AILog.Cleanup)
	if setting.Enabled == nil || !*setting.Enabled {
		return
	}
	if _, err := aiLogCleanupCron.AddFunc(setting.Cron, func() {
		removed, err := DeleteAICallLogsOlderThan(setting.RetentionDays)
		if err != nil {
			log.Printf("scheduled ai log cleanup failed err=%v", err)
			return
		}
		log.Printf("scheduled ai log cleanup done removed=%d retentionDays=%d", removed, setting.RetentionDays)
	}); err != nil {
		log.Printf("add ai log cleanup cron failed cron=%s err=%v", setting.Cron, err)
	}
}

func normalizeAILogCleanupSetting(setting model.AILogCleanupSetting) model.AILogCleanupSetting {
	if setting.Cron == "" {
		setting.Cron = defaultAILogCron
	}
	if setting.RetentionDays <= 0 {
		setting.RetentionDays = defaultAILogRetention
	}
	if setting.Enabled == nil {
		enabled := false
		setting.Enabled = &enabled
	}
	return setting
}

func normalizeAILogSetting(setting model.AILogSetting) model.AILogSetting {
	setting.Cleanup = normalizeAILogCleanupSetting(setting.Cleanup)
	return setting
}

func normalizeAICallResponseLog(responseBody string, errorMessage string) string {
	responseBody = strings.TrimSpace(responseBody)
	if responseBody == "" {
		return ""
	}
	formatted := formatAICallLogPayload(responseBody)
	reason := extractAICallFailureReason(errorMessage, nil)
	if reason == "" {
		reason = extractAICallFailureReason(responseBody, nil)
	}
	if reason == "" {
		return formatted
	}
	if strings.HasPrefix(formatted, "失败原因:") {
		return formatted
	}
	return "失败原因: " + reason + "\n\n原始返回:\n" + formatted
}

func normalizeAICallErrorLog(errorMessage string, responseBody string, failed *bool) string {
	if reason := extractAICallFailureReason(errorMessage, nil); reason != "" {
		return reason
	}
	if reason := extractAICallFailureReason(responseBody, failed); reason != "" {
		return reason
	}
	return cleanPlainLogText(errorMessage)
}

func formatAICallLogPayload(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var payload any
	if err := json.Unmarshal([]byte(raw), &payload); err == nil {
		redactLargeLogStrings(&payload)
		if encoded, err := json.MarshalIndent(payload, "", "  "); err == nil {
			return string(encoded)
		}
	}
	if strings.Contains(raw, "\ndata:") || strings.HasPrefix(raw, "data:") || strings.Contains(raw, "\nevent:") || strings.HasPrefix(raw, "event:") {
		return formatEventStreamLog(raw)
	}
	return redactLargePlainLogText(raw)
}

func formatEventStreamLog(raw string) string {
	lines := strings.Split(raw, "\n")
	formatted := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "data:") {
			formatted = append(formatted, redactLargePlainLogText(line))
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
		if data == "" || data == "[DONE]" {
			formatted = append(formatted, line)
			continue
		}
		var payload any
		if err := json.Unmarshal([]byte(data), &payload); err != nil {
			formatted = append(formatted, redactLargePlainLogText(line))
			continue
		}
		redactLargeLogStrings(&payload)
		encoded, err := json.Marshal(payload)
		if err != nil {
			formatted = append(formatted, redactLargePlainLogText(line))
			continue
		}
		formatted = append(formatted, "data: "+string(encoded))
	}
	return strings.TrimSpace(strings.Join(formatted, "\n"))
}

func extractAICallFailureReason(raw string, failed *bool) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var payload any
	if err := json.Unmarshal([]byte(raw), &payload); err == nil {
		reasons := []string{}
		collectAICallFailureReasons(payload, &reasons, failed)
		return strings.Join(dedupeStrings(reasons), "；")
	}
	cleaned := cleanPlainLogText(raw)
	if cleaned == "" || looksLikeSuccessfulLogText(cleaned) {
		return ""
	}
	return cleaned
}

func collectAICallFailureReasons(value any, reasons *[]string, failed *bool) {
	switch typed := value.(type) {
	case map[string]any:
		if message := stringField(typed, "message"); message != "" {
			*reasons = append(*reasons, message)
		}
		if message := stringField(typed, "msg"); message != "" {
			*reasons = append(*reasons, message)
		}
		if detail := stringField(typed, "detail"); detail != "" {
			*reasons = append(*reasons, detail)
		}
		if reason := stringField(typed, "reason"); reason != "" {
			*reasons = append(*reasons, reason)
		}
		if errValue, ok := typed["error"]; ok && errValue != nil {
			before := len(*reasons)
			if message, ok := errValue.(string); ok && strings.TrimSpace(message) != "" {
				*reasons = append(*reasons, strings.TrimSpace(message))
			} else {
				collectAICallFailureReasons(errValue, reasons, failed)
			}
			if failed != nil && len(*reasons) > before {
				*failed = true
			}
		}
		status := strings.ToLower(stringField(typed, "status"))
		typeName := stringField(typed, "type")
		if status == "failed" || status == "incomplete" || status == "cancelled" || status == "canceled" {
			if failed != nil {
				*failed = true
			}
			if typeName == "image_generation_call" {
				*reasons = append(*reasons, "Responses 图像生成调用失败：image_generation_call 状态为 "+status+"，接口未返回具体错误原因")
			} else if typeName != "" {
				*reasons = append(*reasons, typeName+" 状态为 "+status)
			} else {
				*reasons = append(*reasons, "状态为 "+status)
			}
		}
		for key, item := range typed {
			if key == "instructions" || key == "prompt" || key == "requestBody" || key == "responseBody" {
				continue
			}
			collectAICallFailureReasons(item, reasons, failed)
		}
	case []any:
		for _, item := range typed {
			collectAICallFailureReasons(item, reasons, failed)
		}
	}
}

func stringField(values map[string]any, key string) string {
	value, ok := values[key]
	if !ok || value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case float64:
		if typed == float64(int64(typed)) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return ""
	}
}

func dedupeStrings(values []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, value := range values {
		value = cleanPlainLogText(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

func cleanPlainLogText(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	value = longDataURLPattern.ReplaceAllString(value, "[redacted image data]")
	value = longBase64TextPattern.ReplaceAllString(value, `"[redacted large base64/string]"`)
	value = html.UnescapeString(htmlTagPattern.ReplaceAllString(value, " "))
	value = whitespacePattern.ReplaceAllString(value, " ")
	value = strings.TrimSpace(value)
	if len(value) > aiLogErrorTextLimit {
		return value[:aiLogErrorTextLimit] + "\n... [truncated]"
	}
	return value
}

func redactLargePlainLogText(value string) string {
	value = longDataURLPattern.ReplaceAllString(value, "[redacted image data]")
	value = longBase64TextPattern.ReplaceAllString(value, `"[redacted large base64/string]"`)
	return strings.TrimSpace(value)
}

func redactLargeLogStrings(value *any) {
	switch typed := (*value).(type) {
	case map[string]any:
		for key, item := range typed {
			if text, ok := item.(string); ok && isLargeLogString(text) {
				typed[key] = fmt.Sprintf("[redacted large string len=%d]", len(text))
				continue
			}
			redactLargeLogStrings(&item)
			typed[key] = item
		}
	case []any:
		for index, item := range typed {
			redactLargeLogStrings(&item)
			typed[index] = item
		}
	}
}

func isLargeLogString(value string) bool {
	if strings.HasPrefix(value, "data:image/") {
		return true
	}
	return len(value) > 4096 && looksLikeLogBase64(value)
}

func looksLikeLogBase64(value string) bool {
	for _, char := range value[:min(len(value), 256)] {
		if !(char >= 'A' && char <= 'Z' || char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '+' || char == '/' || char == '=') {
			return false
		}
	}
	return true
}

func looksLikeSuccessfulLogText(value string) bool {
	lower := strings.ToLower(value)
	return !strings.Contains(lower, "error") &&
		!strings.Contains(lower, "failed") &&
		!strings.Contains(lower, "fail") &&
		!strings.Contains(lower, "timeout") &&
		!strings.Contains(lower, "stream_read_error") &&
		!strings.Contains(lower, "502") &&
		!strings.Contains(lower, "500") &&
		!strings.Contains(lower, "429") &&
		!strings.Contains(lower, "401") &&
		!strings.Contains(lower, "403")
}

func truncateLogText(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "\n... [truncated]"
}
