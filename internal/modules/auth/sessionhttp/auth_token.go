package sessionhttp

import (
	"net/http"
	"strings"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
)

const (
	// AccessTokenCookieName 供浏览器同源资源请求（地址栏、img/video）携带；HttpOnly 防 XSS 窃取。
	AccessTokenCookieName = "mfncanvas_access"
	// RefreshTokenCookieName 仅发送到 /api/auth 路径，缩短暴露面。
	RefreshTokenCookieName = "mfncanvas_refresh"
)

type TokenSource string

const (
	TokenSourceNone   TokenSource = ""
	TokenSourceBearer TokenSource = "bearer"
	TokenSourceCookie TokenSource = "cookie"
)

// ParseRequestToken 实现认证优先级契约：
// 只要请求带了 Authorization 头，就只按 Bearer 解析；scheme 必须精确为区分大小写的 "Bearer "，
// 任意非法 scheme/空 token/多值头都直接返回 401，绝不回退到 Cookie；
// 只有完全缺失 Authorization 时才读取 access Cookie。
func ParseRequestToken(r *http.Request) (string, TokenSource, error) {
	if r == nil {
		return "", TokenSourceNone, UnauthorizedTokenError()
	}
	if values := r.Header.Values("Authorization"); len(values) > 0 {
		if len(values) != 1 {
			return "", TokenSourceNone, UnauthorizedTokenError()
		}
		token, ok := parseExactBearerHeader(values[0])
		if !ok {
			return "", TokenSourceNone, UnauthorizedTokenError()
		}
		return token, TokenSourceBearer, nil
	}
	cookie, err := r.Cookie(AccessTokenCookieName)
	if err != nil || cookie == nil || strings.TrimSpace(cookie.Value) == "" {
		return "", TokenSourceNone, nil
	}
	return strings.TrimSpace(cookie.Value), TokenSourceCookie, nil
}

// parseExactBearerHeader 严格解析 "Bearer <token>"：
// 只接受精确大小写的 Bearer 前缀和一个非空且不含空白字符的 token，避免非法 scheme 被误判为已认证。
func parseExactBearerHeader(raw string) (string, bool) {
	const prefix = "Bearer "
	if !strings.HasPrefix(raw, prefix) {
		return "", false
	}
	token := raw[len(prefix):]
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", false
	}
	return token, true
}

func UnauthorizedTokenError() error {
	err := kernel.Unauthorized("登录状态无效")
	err.Reason = kernel.ReasonUnauthorized
	return err
}

// SetAccessTokenCookie 在登录/刷新成功时写入；Path=/api 让所有 API 与资源请求自动携带。
func SetAccessTokenCookie(w http.ResponseWriter, r *http.Request, token string, maxAgeSeconds int) {
	token = strings.TrimSpace(token)
	if w == nil {
		return
	}
	if token == "" || maxAgeSeconds <= 0 {
		ClearAccessTokenCookie(w, r)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     AccessTokenCookieName,
		Value:    token,
		Path:     "/api",
		MaxAge:   maxAgeSeconds,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   cookieSecure(r),
	})
}

// SetRefreshTokenCookie 写入 refresh Cookie；Path 限定 /api/auth，避免随普通接口发送。
func SetRefreshTokenCookie(w http.ResponseWriter, r *http.Request, token string, maxAgeSeconds int) {
	token = strings.TrimSpace(token)
	if w == nil {
		return
	}
	if token == "" || maxAgeSeconds <= 0 {
		ClearRefreshTokenCookie(w, r)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     RefreshTokenCookieName,
		Value:    token,
		Path:     "/api/auth",
		MaxAge:   maxAgeSeconds,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   cookieSecure(r),
	})
}

// SetAuthCookies 一次写入浏览器会话的两枚 Cookie。
func SetAuthCookies(w http.ResponseWriter, r *http.Request, accessToken string, refreshToken string, accessMaxAge int, refreshMaxAge int) {
	SetAccessTokenCookie(w, r, accessToken, accessMaxAge)
	SetRefreshTokenCookie(w, r, refreshToken, refreshMaxAge)
}

// ClearAccessTokenCookie 登出或吊销会话时清除；属性与设置 Cookie 保持一致（含 Secure）。
func ClearAccessTokenCookie(w http.ResponseWriter, r *http.Request) {
	if w == nil {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     AccessTokenCookieName,
		Value:    "",
		Path:     "/api",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   cookieSecure(r),
	})
}

// ClearRefreshTokenCookie 清除 refresh Cookie；属性与设置 Cookie 保持一致（含 Secure）。
func ClearRefreshTokenCookie(w http.ResponseWriter, r *http.Request) {
	if w == nil {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     RefreshTokenCookieName,
		Value:    "",
		Path:     "/api/auth",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   cookieSecure(r),
	})
}

// ClearAuthCookies 登出、刷新认证失败或撤销时同时过期两枚 Cookie。
func ClearAuthCookies(w http.ResponseWriter, r *http.Request) {
	ClearAccessTokenCookie(w, r)
	ClearRefreshTokenCookie(w, r)
}

func cookieSecure(r *http.Request) bool {
	if config.IsProduction() {
		return true
	}
	if r != nil && r.TLS != nil {
		return true
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(config.Cfg.PublicBaseURL)), "https://")
}
