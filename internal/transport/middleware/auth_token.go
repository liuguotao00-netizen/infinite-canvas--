package middleware

import (
	"mfncanvas/internal/modules/auth/sessionhttp"

	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
)

// hasExactBearerAuthorization 判断请求是否携带唯一且格式精确的 Bearer Authorization 头。
func hasExactBearerAuthorization(r *http.Request) bool {
	if r == nil {
		return false
	}
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return false
	}
	_, source, err := sessionhttp.ParseRequestToken(r)
	ok := err == nil && source == sessionhttp.TokenSourceBearer
	return ok
}

// archtest:immutable 只读哨兵错误：初始化后不再修改。
var errCSRFFailed error = func() error {
	err := kernel.NewAppError(http.StatusForbidden, "跨站请求校验失败")
	err.Reason = kernel.ReasonCSRFFailed
	return err
}()

// isCSRFCookieWritingPath 判断是否即使没有 Cookie 也必须同源校验的会写 Cookie 认证端点。
// 所有浏览器认证写端点（登录/注册/短信/重置密码/刷新/登出/管理端登录）都要求同源 Origin/Referer。
func isCSRFCookieWritingPath(path string) bool {
	switch path {
	case "/api/auth/login", "/api/auth/register", "/api/auth/sms/login",
		"/api/auth/sms/send", "/api/auth/sms/verify", "/api/auth/sms/send-bound",
		"/api/auth/password/reset", "/api/auth/refresh", "/api/auth/logout",
		"/api/admin/login":
		return true
	default:
		return false
	}
}

func requestHasAuthCookie(r *http.Request) bool {
	if r == nil {
		return false
	}
	for _, name := range []string{sessionhttp.AccessTokenCookieName, sessionhttp.RefreshTokenCookieName} {
		if cookie, err := r.Cookie(name); err == nil && cookie != nil && cookie.Value != "" {
			return true
		}
	}
	return false
}

func csrfExemptPath(path string) bool {
	// 机器 Bearer 端点永不写 Cookie，不需要 CSRF 校验。
	return path == "/api/auth/token" || strings.HasPrefix(path, "/api/auth/token/")
}

// RequestNeedsCSRF 判断请求是否需要同源校验：只有 Cookie 认证的写请求与写 Cookie 的认证端点需要。
func RequestNeedsCSRF(r *http.Request) bool {
	if r == nil {
		return false
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	if csrfExemptPath(r.URL.Path) {
		return false
	}
	// 只有合法的精确 Bearer 机器请求才跳过 CSRF；非法 scheme 不能用来绕过写 Cookie 端点的同源校验。
	if len(r.Header.Values("Authorization")) > 0 {
		return !hasExactBearerAuthorization(r)
	}
	return isCSRFCookieWritingPath(r.URL.Path) || requestHasAuthCookie(r)
}

// ValidateCSRF 严格校验 Origin/Referer 与本站同源：缺失、null、跨域一律拒绝。
func ValidateCSRF(r *http.Request, trustedOrigins ...string) error {
	if r == nil {
		return errCSRFFailed
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		referer := strings.TrimSpace(r.Header.Get("Referer"))
		if referer == "" {
			return errCSRFFailed
		}
		origin = originFromURL(referer)
		if origin == "" {
			return errCSRFFailed
		}
	}
	if strings.EqualFold(origin, "null") {
		return errCSRFFailed
	}
	expected := make([]string, 0, len(trustedOrigins)+2)
	expected = append(expected, trustedOrigins...)
	if base := normalizeOrigin(config.Cfg.PublicBaseURL); base != "" {
		expected = append(expected, base)
	}
	expected = append(expected, requestOrigin(r))
	normalized := normalizeOrigin(origin)
	if normalized == "" {
		return errCSRFFailed
	}
	for _, candidate := range expected {
		if candidate != "" && normalized == candidate {
			return nil
		}
	}
	return errCSRFFailed
}

func originFromURL(raw string) string {
	candidate := normalizeOrigin(raw)
	if candidate == "" {
		return ""
	}
	// normalizeOrigin 只保留 scheme://host；非法 URL 已在其中被过滤。
	return candidate
}

func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r != nil && r.TLS != nil {
		scheme = "https"
	}
	if r == nil {
		return ""
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return ""
	}
	return normalizeOrigin(scheme + "://" + host)
}

func normalizeOrigin(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	idx := strings.Index(raw, "://")
	if idx <= 0 {
		return ""
	}
	scheme := strings.ToLower(raw[:idx])
	if scheme != "http" && scheme != "https" {
		return ""
	}
	rest := raw[idx+3:]
	if cut := strings.IndexAny(rest, "/?#"); cut >= 0 {
		rest = rest[:cut]
	}
	rest = strings.ToLower(rest)
	if rest == "" || strings.Contains(rest, "@") || strings.ContainsAny(rest, " \t\r\n") {
		return ""
	}
	return scheme + "://" + rest
}

// CSRFMiddleware 是 Gin 全局中间件；放在认证中间件之前也能按 Cookie/路径准确判断。
// 校验失败时写统一 403 信封并调用 c.Abort()，确保后续 handler 绝不执行（避免产生副作用）。
func CSRFMiddleware() gin.HandlerFunc {
	protection := http.NewCrossOriginProtection()
	if origin := normalizeOrigin(config.Cfg.PublicBaseURL); origin != "" {
		_ = protection.AddTrustedOrigin(origin)
	}
	return func(c *gin.Context) {
		if !RequestNeedsCSRF(c.Request) {
			c.Next()
			return
		}
		if err := protection.Check(c.Request); err != nil {
			failCSRF(c)
			return
		}
		if err := ValidateCSRF(c.Request); err != nil {
			failCSRF(c)
			return
		}
		c.Next()
	}
}

func failCSRF(c *gin.Context) {
	Fail(c.Writer, errCSRFFailed)
	c.Abort()
}

// Fail 供中间件内部复用统一错误信封，避免直接 import httpx 造成循环依赖。
func Fail(w http.ResponseWriter, err error) {
	writeError(w, err)
}
