package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsrepository "mfncanvas/internal/modules/logs/repository"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/kernel"
)

const (
	// DefaultClientDiagnosticRetentionDays 客户端诊断报告默认保留天数（7 天定时清理）。
	DefaultClientDiagnosticRetentionDays = 7
	// MaxClientDiagnosticRetentionDays 手动清理允许配置的最大保留天数。
	MaxClientDiagnosticRetentionDays = 365
	// MaxClientDiagnosticEvents 单份诊断报告最多保留的事件条数。
	MaxClientDiagnosticEvents = 300
	// MaxClientDiagnosticDetailRunes 单条事件 detail 截断字符上限。
	MaxClientDiagnosticDetailRunes = 1500
	// MaxClientDiagnosticPayloadBytes HTTP 请求体与落库 payload_json 硬上限（64 KiB）。
	MaxClientDiagnosticPayloadBytes = 64 << 10

	maxDiagnosticContextKeys   = 64
	maxDiagnosticContextDepth  = 6
	maxDiagnosticContextItems  = 50
	clientDiagnosticCleanupKey = "client-diagnostic-cleanup"
)

var (
	diagnosticURLPattern = regexp.MustCompile(`https?://[^\s"'<>)\]]+`)
	// 匹配相对路径带查询串（如 /api/v1/files?token=xxx 或 /canvas/p1?sig=abc），剥离 ? 后的全部 query 参数。
	diagnosticRelativeQueryPattern = regexp.MustCompile(`(^|[\s"'(\[=:])(/[A-Za-z0-9_./:-]+)\?[^\s"'<>)\]]+`)
	diagnosticSecretKeyPattern     = regexp.MustCompile(`(?i)(?:authorization|proxy-authorization|cookie|set-cookie|api[_-]?key|apikey|access[_-]?token|refresh[_-]?token|id[_-]?token|session[_-]?token|secret|password|passwd|token|signature|private[_-]?key|credential)`)
	diagnosticSecretKVPattern      = regexp.MustCompile(`(?i)\b(authorization|proxy-authorization|cookie|set-cookie|x-api-key|x-goog-api-key|api[_-]?key|apikey|secret[_-]?key|secretaccesskey|secret|session[_-]?token|access[_-]?token|refresh[_-]?token|id[_-]?token|password|passwd|token|signature|private[_-]?key)\s*([:=])\s*("[^"]*"|'[^']*'|[^\s,;&'"}\])]+)`)
)

// NormalizeDiagnosticRoute 归一化客户端路由路径：剥离 URL scheme/host、userinfo、query 参数与 fragment，
// 去除非根路径末尾多余斜杠，并按列宽 255 runes 截断防 SQLSTATE 22001。
func NormalizeDiagnosticRoute(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		if parsed, err := url.Parse(trimmed); err == nil {
			trimmed = parsed.Path
			if trimmed == "" {
				trimmed = "/"
			}
		}
	}
	if idx := strings.IndexAny(trimmed, "?#"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	trimmed = strings.TrimSpace(trimmed)
	for len(trimmed) > 1 && strings.HasSuffix(trimmed, "/") {
		trimmed = strings.TrimSuffix(trimmed, "/")
	}
	trimmed = redactDiagnosticSecrets(trimmed)
	return kernel.TruncateRunes(trimmed, 255)
}

// ComputeDiagnosticFingerprint 按确定性规则生成故障聚合指纹（SHA-256 前 16 位小写十六进制）：
// 取归一化 route + 倒序命中的最新高优事件（优先崩溃/未捕获异常/错误边界 error，其次最新 error，再次最新 warning/warn，仍无则回退 summary）
// 的 category + code + message 首行。
func ComputeDiagnosticFingerprint(route, summary string, events []logsdto.ClientDiagnosticEvent) string {
	normRoute := NormalizeDiagnosticRoute(route)
	category := ""
	code := ""
	messageLine := firstLineDiagnosticText(summary)

	if target, ok := pickPrimaryDiagnosticEvent(events); ok {
		category = strings.ToLower(strings.TrimSpace(target.Category))
		code = strings.TrimSpace(target.Code)
		messageLine = firstLineDiagnosticText(target.Message)
		if messageLine == "" {
			messageLine = firstLineDiagnosticText(summary)
		}
	}

	canonical := normRoute + "\n" + category + "\n" + code + "\n" + messageLine
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])[:16]
}

// BuildClientDiagnosticReport 对客户端诊断上报执行服务端二次脱敏、列宽安全截断、指纹计算与 64 KiB 体积约束，
// 构造可直接落库的持久化记录投影。
func BuildClientDiagnosticReport(
	userID, username string,
	req logsdto.CreateClientDiagnosticReportRequest,
	now time.Time,
) logsdto.ClientDiagnosticReportRecord {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	route := NormalizeDiagnosticRoute(req.Route)
	events := sanitizeDiagnosticEvents(req.Events)
	errorCount := 0
	for _, ev := range events {
		if ev.Level == "error" {
			errorCount++
		}
	}

	summary := sanitizeDiagnosticText(req.Summary, 255)
	if summary == "" {
		if primary, ok := pickPrimaryDiagnosticEvent(events); ok && primary.Message != "" {
			summary = kernel.TruncateRunes(firstLineDiagnosticText(primary.Message), 255)
		} else if latestMsg := latestNonEmptyDiagnosticMessage(events); latestMsg != "" {
			summary = kernel.TruncateRunes(firstLineDiagnosticText(latestMsg), 255)
		} else {
			summary = "客户端诊断报告"
		}
	}

	fingerprint := ComputeDiagnosticFingerprint(route, summary, events)
	sanitizedContext := sanitizeDiagnosticContext(req.Context)
	payloadJSON := marshalBoundedDiagnosticPayload(sanitizedContext, events)

	return logsdto.ClientDiagnosticReportRecord{
		ID:          "diag_" + uuid.NewString(),
		UserID:      kernel.TruncateRunes(strings.TrimSpace(userID), 64),
		Username:    kernel.TruncateRunes(strings.TrimSpace(username), 128),
		ProjectID:   kernel.TruncateRunes(strings.TrimSpace(req.ProjectID), 64),
		Route:       route,
		Fingerprint: kernel.TruncateRunes(fingerprint, 64),
		Summary:     summary,
		ErrorCount:  errorCount,
		UserAgent:   kernel.TruncateRunes(sanitizeDiagnosticText(req.UserAgent, 512), 512),
		PayloadJSON: payloadJSON,
		CreatedAt:   now,
	}
}

// DecodeClientDiagnosticPayload 将落库 payload_json 反序列化为结构化载荷，确保 events 永不为 nil。
func DecodeClientDiagnosticPayload(raw string) logsdto.ClientDiagnosticPayload {
	var payload logsdto.ClientDiagnosticPayload
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		_ = json.Unmarshal([]byte(trimmed), &payload)
	}
	if payload.Events == nil {
		payload.Events = []logsdto.ClientDiagnosticEvent{}
	}
	return payload
}

// DeleteClientDiagnosticReportsOlderThanWithLock 在独占数据库连接上通过 PG 咨询锁互斥执行客户端诊断清理。
// retentionDays == 0 表示立即清理截至当前时间的全部诊断报告。
func DeleteClientDiagnosticReportsOlderThanWithLock(ctx context.Context, store *gorm.DB, retentionDays int) (int64, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cutoff := diagnosticCleanupCutoff(time.Now().UTC(), retentionDays)
	var removed int64
	acquired, err := database.TryWithAdvisoryLock(ctx, store, clientDiagnosticCleanupKey, func(lockCtx context.Context) error {
		count, deleteErr := logsrepository.NewStore(store.WithContext(lockCtx)).DeleteClientDiagnosticReportsBefore(lockCtx, cutoff)
		if deleteErr != nil {
			return deleteErr
		}
		removed = count
		return nil
	})
	if err != nil || !acquired {
		return 0, acquired, err
	}
	return removed, true, nil
}

// DeleteClientDiagnosticReportsOlderThan 供定时清理任务调用：未抢到咨询锁时静默跳过返回 (0, nil)。
func DeleteClientDiagnosticReportsOlderThan(ctx context.Context, store *gorm.DB, retentionDays int) (int64, error) {
	if retentionDays <= 0 {
		retentionDays = DefaultClientDiagnosticRetentionDays
	}
	removed, acquired, err := DeleteClientDiagnosticReportsOlderThanWithLock(ctx, store, retentionDays)
	if err != nil || !acquired {
		return 0, err
	}
	return removed, nil
}

func diagnosticCleanupCutoff(now time.Time, retentionDays int) time.Time {
	if retentionDays <= 0 {
		// 保留 0 天表示清空截至当前时刻的所有报告，加 1 秒裕量覆盖同毫秒写入。
		return now.Add(time.Second)
	}
	return now.AddDate(0, 0, -retentionDays)
}

// pickPrimaryDiagnosticEvent 从事件数组尾部向前遍历（最新优先）挑选代表当前故障现场的主事件：
// 1) 最新发生的崩溃/未捕获异常/错误边界 error 事件；
// 2) 最新发生的任意 error 级别事件；
// 3) 最新发生的 warning/warn 级别事件。
// 避免早期历史无关 404 等陈旧错误劫持当前白屏崩溃指纹。
func pickPrimaryDiagnosticEvent(events []logsdto.ClientDiagnosticEvent) (logsdto.ClientDiagnosticEvent, bool) {
	for i := len(events) - 1; i >= 0; i-- {
		if isDiagnosticCrashEvent(events[i]) {
			return events[i], true
		}
	}
	for i := len(events) - 1; i >= 0; i-- {
		if normalizeDiagnosticLevel(events[i].Level) == "error" {
			return events[i], true
		}
	}
	for i := len(events) - 1; i >= 0; i-- {
		if isDiagnosticWarningLevel(normalizeDiagnosticLevel(events[i].Level)) {
			return events[i], true
		}
	}
	return logsdto.ClientDiagnosticEvent{}, false
}

// isDiagnosticCrashEvent 判断事件是否属于崩溃/未捕获异常/错误边界等最高优先级故障事件。
func isDiagnosticCrashEvent(ev logsdto.ClientDiagnosticEvent) bool {
	if normalizeDiagnosticLevel(ev.Level) != "error" {
		return false
	}
	category := strings.ToLower(strings.TrimSpace(ev.Category))
	switch category {
	case "runtime", "crash", "error_boundary", "errorboundary":
		return true
	}
	code := strings.ToLower(strings.TrimSpace(ev.Code))
	if code == "" {
		return false
	}
	for _, marker := range []string{
		"window_error",
		"unhandled_rejection",
		"react_render_error",
		"node_render_error",
		"error_boundary",
		"errorboundary",
		"render_error",
		"crash",
		"uncaught",
		"unhandled",
	} {
		if strings.Contains(code, marker) {
			return true
		}
	}
	return false
}

func latestNonEmptyDiagnosticMessage(events []logsdto.ClientDiagnosticEvent) string {
	for i := len(events) - 1; i >= 0; i-- {
		if msg := strings.TrimSpace(events[i].Message); msg != "" {
			return msg
		}
	}
	return ""
}

func normalizeDiagnosticLevel(raw string) string {
	level := strings.ToLower(strings.TrimSpace(raw))
	if level == "" {
		return "info"
	}
	return kernel.TruncateRunes(level, 16)
}

func isDiagnosticWarningLevel(level string) bool {
	return level == "warn" || level == "warning"
}

func isDiagnosticHighPriorityLevel(level string) bool {
	return level == "error" || isDiagnosticWarningLevel(level)
}

func firstLineDiagnosticText(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if idx := strings.IndexAny(trimmed, "\r\n"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	return strings.TrimSpace(whitespacePattern.ReplaceAllString(trimmed, " "))
}

func sanitizeDiagnosticEvents(events []logsdto.ClientDiagnosticEvent) []logsdto.ClientDiagnosticEvent {
	if len(events) == 0 {
		return []logsdto.ClientDiagnosticEvent{}
	}
	if len(events) > MaxClientDiagnosticEvents {
		events = events[len(events)-MaxClientDiagnosticEvents:]
	}
	out := make([]logsdto.ClientDiagnosticEvent, 0, len(events))
	for _, ev := range events {
		httpStatus := ev.HTTPStatus
		if httpStatus < 0 || httpStatus > 999 {
			httpStatus = 0
		}
		durationMs := ev.DurationMs
		if durationMs < 0 {
			durationMs = 0
		}
		out = append(out, logsdto.ClientDiagnosticEvent{
			ID:         kernel.TruncateRunes(strings.TrimSpace(ev.ID), 64),
			Timestamp:  kernel.TruncateRunes(strings.TrimSpace(ev.Timestamp), 64),
			Level:      normalizeDiagnosticLevel(ev.Level),
			Category:   kernel.TruncateRunes(strings.ToLower(strings.TrimSpace(ev.Category)), 32),
			Code:       sanitizeDiagnosticText(ev.Code, 64),
			Message:    sanitizeDiagnosticText(ev.Message, 500),
			Route:      NormalizeDiagnosticRoute(ev.Route),
			HTTPStatus: httpStatus,
			DurationMs: durationMs,
			RequestID:  kernel.TruncateRunes(strings.TrimSpace(ev.RequestID), 96),
			ProjectID:  kernel.TruncateRunes(strings.TrimSpace(ev.ProjectID), 64),
			NodeID:     kernel.TruncateRunes(strings.TrimSpace(ev.NodeID), 64),
			Detail:     sanitizeDiagnosticText(ev.Detail, MaxClientDiagnosticDetailRunes),
		})
	}
	return out
}

func sanitizeDiagnosticText(raw string, maxRunes int) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	cleaned := stripURLQueriesInText(trimmed)
	cleaned = redactDiagnosticSecrets(cleaned)
	cleaned = longDataURLPattern.ReplaceAllString(cleaned, "[redacted image data]")
	cleaned = longBase64TextPattern.ReplaceAllString(cleaned, `"[redacted large base64/string]"`)
	return kernel.TruncateRunes(strings.TrimSpace(cleaned), maxRunes)
}

func stripURLQueriesInText(text string) string {
	text = diagnosticURLPattern.ReplaceAllStringFunc(text, func(matched string) string {
		parsed, err := url.Parse(matched)
		if err != nil {
			if idx := strings.IndexAny(matched, "?#"); idx >= 0 {
				return matched[:idx]
			}
			return matched
		}
		parsed.User = nil
		parsed.RawQuery = ""
		parsed.Fragment = ""
		return parsed.String()
	})
	return diagnosticRelativeQueryPattern.ReplaceAllString(text, "$1$2")
}

func redactDiagnosticSecrets(text string) string {
	if text == "" {
		return ""
	}
	text = redactSecretsInPlainText(text)
	text = diagnosticSecretKVPattern.ReplaceAllString(text, "$1$2[REDACTED]")
	return text
}

func sanitizeDiagnosticContext(src map[string]any) map[string]any {
	if len(src) == 0 {
		return nil
	}
	sanitized, _ := sanitizeDiagnosticValue(src, 0).(map[string]any)
	if len(sanitized) == 0 {
		return nil
	}
	return sanitized
}

func sanitizeDiagnosticValue(value any, depth int) any {
	if value == nil {
		return nil
	}
	if depth >= maxDiagnosticContextDepth {
		return "[truncated]"
	}
	switch typed := value.(type) {
	case string:
		return sanitizeDiagnosticText(typed, 500)
	case bool, int, int64, float64:
		return typed
	case map[string]any:
		out := make(map[string]any, min(len(typed), maxDiagnosticContextKeys))
		count := 0
		for key, item := range typed {
			if count >= maxDiagnosticContextKeys {
				break
			}
			cleanKey := kernel.TruncateRunes(strings.TrimSpace(key), 64)
			if cleanKey == "" {
				continue
			}
			count++
			if diagnosticSecretKeyPattern.MatchString(cleanKey) {
				out[cleanKey] = "[REDACTED]"
				continue
			}
			out[cleanKey] = sanitizeDiagnosticValue(item, depth+1)
		}
		return out
	case []any:
		limit := min(len(typed), maxDiagnosticContextItems)
		out := make([]any, 0, limit)
		for i := 0; i < limit; i++ {
			out = append(out, sanitizeDiagnosticValue(typed[i], depth+1))
		}
		return out
	default:
		return sanitizeDiagnosticText(fmt.Sprint(typed), 500)
	}
}

// marshalBoundedDiagnosticPayload 保证最终落库 payload_json 严格不超过 64 KiB：
// 超限时先按从旧到新裁剪 info/debug 事件，仍超限则丢弃头部陈旧事件并保留尾部最新事件，极端情况裁剪 context 兜底。
func marshalBoundedDiagnosticPayload(ctxMap map[string]any, events []logsdto.ClientDiagnosticEvent) string {
	if events == nil {
		events = []logsdto.ClientDiagnosticEvent{}
	}
	encode := func(c map[string]any, evs []logsdto.ClientDiagnosticEvent) []byte {
		if evs == nil {
			evs = []logsdto.ClientDiagnosticEvent{}
		}
		raw, err := json.Marshal(logsdto.ClientDiagnosticPayload{Context: c, Events: evs})
		if err != nil {
			return []byte(`{"events":[]}`)
		}
		return raw
	}

	if raw := encode(ctxMap, events); len(raw) <= MaxClientDiagnosticPayloadBytes {
		return string(raw)
	}

	// 第一阶段：收集所有低优先级（非 error/warning）事件下标，从旧到新二分裁剪，尽量保留较新 info 事件。
	lowIndices := make([]int, 0, len(events))
	for i, ev := range events {
		if !isDiagnosticHighPriorityLevel(ev.Level) {
			lowIndices = append(lowIndices, i)
		}
	}
	dropOldestLow := func(dropCount int) []logsdto.ClientDiagnosticEvent {
		if dropCount <= 0 {
			return events
		}
		dropped := make(map[int]struct{}, dropCount)
		for i := 0; i < dropCount && i < len(lowIndices); i++ {
			dropped[lowIndices[i]] = struct{}{}
		}
		filtered := make([]logsdto.ClientDiagnosticEvent, 0, len(events)-len(dropped))
		for i, ev := range events {
			if _, skip := dropped[i]; skip {
				continue
			}
			filtered = append(filtered, ev)
		}
		return filtered
	}

	working := events
	if len(lowIndices) > 0 {
		allLowDropped := dropOldestLow(len(lowIndices))
		if len(encode(ctxMap, allLowDropped)) <= MaxClientDiagnosticPayloadBytes {
			lo, hi := 1, len(lowIndices)
			for lo < hi {
				mid := lo + (hi-lo)/2
				if len(encode(ctxMap, dropOldestLow(mid))) <= MaxClientDiagnosticPayloadBytes {
					hi = mid
				} else {
					lo = mid + 1
				}
			}
			return string(encode(ctxMap, dropOldestLow(lo)))
		}
		working = allLowDropped
	}

	// 第二阶段：剔除全部 info 事件后仍超 64 KiB，丢弃头部陈旧事件、保留尾部最新事件（真实崩溃现场在末尾）。
	if len(working) > 0 {
		lo, hi := 0, len(working)
		for lo < hi {
			mid := lo + (hi-lo+1)/2
			if len(encode(ctxMap, working[len(working)-mid:])) <= MaxClientDiagnosticPayloadBytes {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		if raw := encode(ctxMap, working[len(working)-lo:]); len(raw) <= MaxClientDiagnosticPayloadBytes {
			return string(raw)
		}
	}

	// 第三阶段：context 自身已超出 64 KiB 时退回最小占位上下文并重新尝试保留尾部最新事件。
	fallbackCtx := map[string]any{"truncated": true}
	lo, hi := 0, len(working)
	for lo < hi {
		mid := lo + (hi-lo+1)/2
		if len(encode(fallbackCtx, working[len(working)-mid:])) <= MaxClientDiagnosticPayloadBytes {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(encode(fallbackCtx, working[len(working)-lo:]))
}
