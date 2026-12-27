package canvas

import (
	"net/http"
	"strconv"
	"time"

	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
)

const (
	canvasLeaseRateLimit   = 240
	canvasWriteRateLimit   = 300
	canvasRenameRateLimit  = 60
	canvasDeleteRateLimit  = 60
	canvasShareRateLimit   = 60
	canvasTaskRateLimit    = 60
	canvasVersionRateLimit = 120
)

// enforceCanvasWriteRateLimit 统一执行画布写接口限流：
// - 429 设置 Retry-After 头；
// - 限流基础设施不可用时 fail-closed 返回 503。
func (endpoints Handler) enforceCanvasWriteRateLimit(w http.ResponseWriter, r *http.Request, ownerKey, routeFamily string, limit int, message string) bool {
	unavailable := kernel.NewBusinessError(kernel.ReasonUnavailable, "画布限流服务暂不可用")
	unavailable.Retryable = true
	if endpoints.Rates == nil {
		httpx.FailError(w, unavailable)
		return false
	}
	decision := endpoints.Rates.Check(r.Context(), ownerKey, routeFamily, limit, time.Minute)
	if decision.Unavailable {
		httpx.FailError(w, unavailable)
		return false
	}
	if !decision.Allowed {
		seconds := int(decision.RetryAfter.Seconds())
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		limited := kernel.NewBusinessError(kernel.ReasonRateLimited, message)
		limited.Retryable = true
		httpx.FailError(w, limited)
		return false
	}
	return true
}
