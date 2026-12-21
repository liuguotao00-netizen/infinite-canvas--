package observability

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
)

const (
	headerRequestID = "X-Request-ID"
	headerTraceID   = "X-Trace-ID"
	maxIDLength     = 128
)

// RequestID 生成/透传请求 ID 与链路追踪 ID，并写入响应头与 request context。
// 只接受长度受限且字符安全的传入值，避免日志注入与超长头攻击。
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := sanitizeCorrelationID(c.GetHeader(headerRequestID))
		if requestID == "" {
			requestID = uuid.NewString()
		}
		traceID := sanitizeCorrelationID(c.GetHeader(headerTraceID))
		if traceID == "" {
			traceID = uuid.NewString()
		}
		ctx := WithTraceID(WithRequestID(c.Request.Context(), requestID), traceID)
		c.Request = c.Request.WithContext(ctx)
		c.Set(string(requestIDKey), requestID)
		c.Set(string(traceIDKey), traceID)
		c.Header(headerRequestID, requestID)
		c.Header(headerTraceID, traceID)
		c.Next()
	}
}

func sanitizeCorrelationID(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > maxIDLength {
		return ""
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.' || r == ':' {
			continue
		}
		return ""
	}
	return value
}

// Recover 捕获 handler panic，记录堆栈并返回现有统一 JSON 错误结构，保证客户端契约不退化。
func Recover(logger *slog.Logger) gin.HandlerFunc {
	if logger == nil {
		logger = slog.Default()
	}
	return func(c *gin.Context) {
		defer func() {
			if recovered := recover(); recovered != nil {
				logger.Error("http panic recovered",
					"request_id", RequestIDFromContext(c.Request.Context()),
					"trace_id", TraceIDFromContext(c.Request.Context()),
					"method", c.Request.Method,
					"route", c.FullPath(),
					"panic", RedactString(fmt.Sprint(recovered)),
					"stack", string(debug.Stack()),
				)
				if c.Writer.Written() {
					c.Abort()
					return
				}
				c.Abort()
				httpx.WriteJSONWithStatus(c.Writer, http.StatusInternalServerError, httpx.Response{
					Code:   1,
					Reason: string(kernel.ReasonInternal),
					Msg:    "服务内部错误",
				})
			}
		}()
		c.Next()
	}
}

// AccessLog 记录访问日志并更新 HTTP 指标；只记录安全字段，不记录 query、header、body。
func AccessLog(logger *slog.Logger) gin.HandlerFunc {
	if logger == nil {
		logger = slog.Default()
	}
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		latency := time.Since(start)
		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		status := c.Writer.Status()
		// 只记录路由模板（c.FullPath()），不记录原始 URL path/query，避免公开分享 token 等进入日志。
		logger.Info("http request",
			"request_id", RequestIDFromContext(c.Request.Context()),
			"trace_id", TraceIDFromContext(c.Request.Context()),
			"method", c.Request.Method,
			"route", route,
			"status", status,
			"latency_ms", float64(latency.Microseconds())/1000.0,
			"bytes", c.Writer.Size(),
			"client_ip", c.ClientIP(),
			"user_agent", c.Request.UserAgent(),
		)
	}
}

// MetricsMiddleware 采集 HTTP 请求计数、耗时与并发数。
// 路由标签使用 gin 路由模板而非原始 URL，避免资源 ID 造成高基数爆炸。
func MetricsMiddleware(metrics *Metrics) gin.HandlerFunc {
	if metrics == nil {
		return func(c *gin.Context) { c.Next() }
	}
	return func(c *gin.Context) {
		start := time.Now()
		if metrics.HTTPInflight != nil {
			metrics.HTTPInflight.Inc()
			defer metrics.HTTPInflight.Dec()
		}
		c.Next()
		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		status := strconv.Itoa(c.Writer.Status())
		if metrics.HTTPRequestsTotal != nil {
			metrics.HTTPRequestsTotal.WithLabelValues(c.Request.Method, route, status).Inc()
		}
		if metrics.HTTPRequestDuration != nil {
			metrics.HTTPRequestDuration.WithLabelValues(c.Request.Method, route, status).Observe(time.Since(start).Seconds())
		}
	}
}
