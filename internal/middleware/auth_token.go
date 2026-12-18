package middleware

import (
	"net/http"
	"strings"
)

// AccessTokenCookieName 供浏览器同源资源请求（地址栏、img/video）携带，与 Bearer 等价；HttpOnly 防 XSS 窃取。
const AccessTokenCookieName = "mfncanvas_access"

// AccessTokenFromHTTPRequest Bearer 优先，否则读 HttpOnly Cookie（浏览器媒体/地址栏）。
func AccessTokenFromHTTPRequest(r *http.Request) string {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	token = strings.TrimSpace(token)
	if token != "" {
		return token
	}
	if r == nil {
		return ""
	}
	cookie, err := r.Cookie(AccessTokenCookieName)
	if err != nil || cookie == nil {
		return ""
	}
	return strings.TrimSpace(cookie.Value)
}

// SetAccessTokenCookie 在登录/刷新成功时写入；MaxAge 与 access token 生命周期一致。
func SetAccessTokenCookie(w http.ResponseWriter, r *http.Request, token string, maxAgeSeconds int) {
	token = strings.TrimSpace(token)
	if w == nil {
		return
	}
	if token == "" || maxAgeSeconds <= 0 {
		ClearAccessTokenCookie(w)
		return
	}
	secure := requestIsHTTPS(r)
	http.SetCookie(w, &http.Cookie{
		Name:     AccessTokenCookieName,
		Value:    token,
		Path:     "/api",
		MaxAge:   maxAgeSeconds,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
}

// ClearAccessTokenCookie 登出或吊销会话时清除。
func ClearAccessTokenCookie(w http.ResponseWriter) {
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
	})
}

func requestIsHTTPS(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	if strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return true
	}
	return false
}