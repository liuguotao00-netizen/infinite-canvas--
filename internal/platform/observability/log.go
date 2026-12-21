// Package observability 提供结构化日志、Prometheus 指标、健康检查和 HTTP 观测中间件。
// 该包只依赖平台层与第三方库，禁止反向依赖业务层。
package observability

import (
	"context"
	"log/slog"
	"os"
	"strings"

	"mfncanvas/internal/platform/config"
)

const serviceName = "infinite-canvas"

// NewLogger 按配置构造结构化日志器。
// 日志格式固定为 JSON 或文本，级别无法识别时回退 info，避免错误配置导致进程无法启动。
func NewLogger(cfg config.Config) *slog.Logger {
	level := parseLevel(cfg.LogLevel)
	options := &slog.HandlerOptions{
		Level: level,
		// 统一在日志出口做敏感字段脱敏，覆盖所有后续子系统，而不是依赖调用方自觉。
		ReplaceAttr: redactAttr,
	}
	var handler slog.Handler
	if strings.EqualFold(strings.TrimSpace(cfg.LogFormat), "text") {
		handler = slog.NewTextHandler(os.Stdout, options)
	} else {
		handler = slog.NewJSONHandler(os.Stdout, options)
	}
	return slog.New(handler).With("service", serviceName)
}

func parseLevel(value string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// redactAttr 对敏感 key 的日志属性值做脱敏处理；分组名不参与匹配，避免误伤业务字段。
// error/err 等错误值统一做 URL userinfo 与常见密钥模式脱敏，防止连接串/令牌随错误写入日志。
func redactAttr(groups []string, attr slog.Attr) slog.Attr {
	_ = groups
	if attr.Value.Kind() == slog.KindGroup {
		return attr
	}
	if sensitiveKey(attr.Key) {
		return slog.String(attr.Key, "[REDACTED]")
	}
	if errorKey(attr.Key) {
		return slog.String(attr.Key, RedactString(attr.Value.String()))
	}
	return attr
}

func errorKey(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	return normalized == "err" || normalized == "error" || strings.HasSuffix(normalized, "_error") || strings.HasSuffix(normalized, "_err")
}

func sensitiveKey(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	for _, marker := range []string{
		"password", "passwd", "secret", "token", "authorization",
		"cookie", "credential", "api_key", "apikey", "private_key", "dsn",
	} {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}

// RedactString 用于在非 slog 场景（如 panic 日志或诊断输出、错误属性）脱敏字符串中的敏感片段。
// 覆盖 URL userinfo、query/form 中的 token/password/secret/api_key 以及 Bearer 令牌。
func RedactString(value string) string {
	value = redactURLUserinfo(value)
	value = redactBearerTokens(value)
	return redactSensitiveParams(value)
}

func redactURLUserinfo(value string) string {
	// 连接串中的密码（scheme://user:password@host）是最常见的泄露源；逐个 // 段处理。
	var builder strings.Builder
	rest := value
	for {
		scheme := strings.Index(rest, "://")
		if scheme < 0 {
			builder.WriteString(rest)
			break
		}
		builder.WriteString(rest[:scheme+3])
		rest = rest[scheme+3:]
		// userinfo 只可能出现在 authority 段（到第一个 / ? # 空白 为止）。
		authorityEnd := strings.IndexAny(rest, "/?# \t\r\n\"'")
		if authorityEnd < 0 {
			authorityEnd = len(rest)
		}
		authority := rest[:authorityEnd]
		if at := strings.Index(authority, "@"); at > 0 {
			userinfo := authority[:at]
			if colon := strings.Index(userinfo, ":"); colon >= 0 {
				authority = userinfo[:colon] + ":[REDACTED]" + authority[at:]
			}
		}
		builder.WriteString(authority)
		rest = rest[authorityEnd:]
	}
	return builder.String()
}

func redactBearerTokens(value string) string {
	lower := strings.ToLower(value)
	const marker = "bearer "
	var builder strings.Builder
	cursor := 0
	for {
		index := strings.Index(lower[cursor:], marker)
		if index < 0 {
			builder.WriteString(value[cursor:])
			break
		}
		start := cursor + index
		builder.WriteString(value[cursor : start+len(marker)])
		tokenStart := start + len(marker)
		tokenEnd := tokenStart
		for tokenEnd < len(value) && !strings.ContainsRune(" \t\r\n\"',;", rune(value[tokenEnd])) {
			tokenEnd++
		}
		if tokenEnd > tokenStart {
			builder.WriteString("[REDACTED]")
		}
		cursor = tokenEnd
	}
	return builder.String()
}

func redactSensitiveParams(value string) string {
	markers := []string{"password=", "passwd=", "secret=", "token=", "api_key=", "apikey="}
	lower := strings.ToLower(value)
	for _, marker := range markers {
		if !strings.Contains(lower, marker) {
			continue
		}
		var builder strings.Builder
		remaining := value
		remainingLower := lower
		for {
			index := strings.Index(remainingLower, marker)
			if index < 0 {
				builder.WriteString(remaining)
				break
			}
			builder.WriteString(remaining[:index+len(marker)])
			rest := remaining[index+len(marker):]
			end := strings.IndexAny(rest, "&# \t\r\n\"',;)")
			if end < 0 {
				end = len(rest)
			}
			if end > 0 {
				builder.WriteString("[REDACTED]")
			}
			remaining = rest[end:]
			remainingLower = strings.ToLower(remaining)
		}
		value = builder.String()
		lower = strings.ToLower(value)
	}
	return value
}

// requestIDContextKey 使用私有类型避免与业务 context key 冲突。
type contextKey string

const (
	requestIDKey contextKey = "request_id"
	traceIDKey   contextKey = "trace_id"
)

// WithRequestID 将请求 ID 写入 context，供日志、下游调用和错误追踪复用。
func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDKey, requestID)
}

// WithTraceID 将链路追踪 ID 写入 context。
func WithTraceID(ctx context.Context, traceID string) context.Context {
	return context.WithValue(ctx, traceIDKey, traceID)
}

// RequestIDFromContext 读取当前请求 ID；不存在时返回空字符串。
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	value, _ := ctx.Value(requestIDKey).(string)
	return value
}

// TraceIDFromContext 读取当前链路追踪 ID；不存在时返回空字符串。
func TraceIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	value, _ := ctx.Value(traceIDKey).(string)
	return value
}
