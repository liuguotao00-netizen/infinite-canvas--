package service

import (
	"context"
	"strings"

	"mfncanvas/internal/platform/observability"

	"github.com/google/uuid"
)

// taskTraceIDs 优先沿用 HTTP 中间件写入 context 的 X-Trace-ID / X-Request-ID，
// 外部未提供时再生成新 UUID，保证任务、API 日志与请求链路可关联。
func TaskTraceIDs(ctx context.Context) (traceID, requestID string) {
	traceID = strings.TrimSpace(observability.TraceIDFromContext(ctx))
	requestID = strings.TrimSpace(observability.RequestIDFromContext(ctx))
	if traceID == "" {
		traceID = uuid.NewString()
	}
	if requestID == "" {
		requestID = uuid.NewString()
	}
	return traceID, requestID
}
