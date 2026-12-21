package middleware

import (
	"net/http"

	"mfncanvas/internal/platform/httpx"
)

// writeError 统一走 httpx 错误映射，保持中间件与 handler 的响应信封一致。
func writeError(w http.ResponseWriter, err error) {
	httpx.FailError(w, err)
}
