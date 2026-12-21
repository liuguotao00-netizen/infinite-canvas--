package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
)

// BridgeTokenAuthenticator 校验 Bridge Bearer Token 并返回已认证身份。
type BridgeTokenAuthenticator func(ctx context.Context, token string) (any, error)

// ComfyBridgeAuth 是 Comfy Bridge 路由组的显式鉴权中间件：
// 只接受 Authorization: Bearer <token>，绝不读取或接受浏览器 Cookie 会话；
// 校验通过后把已认证身份写入请求上下文，供 handler 直接复用避免二次查询。
func ComfyBridgeAuth(authenticate BridgeTokenAuthenticator) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := bridgeBearerToken(c.Request)
		if !ok {
			httpx.FailError(c.Writer, bridgeUnauthorizedError("Bridge Token 缺失或格式无效"))
			c.Abort()
			return
		}
		identity, err := authenticate(c.Request.Context(), token)
		if err != nil || identity == nil {
			httpx.FailError(c.Writer, bridgeUnauthorizedError("Bridge Token 无效"))
			c.Abort()
			return
		}
		c.Request = c.Request.WithContext(httpx.WithBridgeIdentity(c.Request.Context(), identity))
		c.Next()
	}
}

// bridgeBearerToken 只解析 Authorization Bearer；存在 Cookie 时同样返回失败，
// 确保用户 Cookie 会话无法访问机器桥接端点。
func bridgeBearerToken(r *http.Request) (string, bool) {
	if r == nil {
		return "", false
	}
	if len(r.Cookies()) > 0 {
		return "", false
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	token := strings.TrimSpace(header[len(prefix):])
	if token == "" || len(token) > 256 {
		return "", false
	}
	return token, true
}

func bridgeUnauthorizedError(message string) error {
	err := kernel.NewAppError(http.StatusUnauthorized, message)
	err.Reason = kernel.ReasonUnauthorized
	return err
}
