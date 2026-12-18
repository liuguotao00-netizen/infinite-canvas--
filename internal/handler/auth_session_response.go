package handler

import (
	"net/http"
	"strings"

	"mfncanvas/internal/config"
	"mfncanvas/internal/middleware"
	"mfncanvas/internal/model"
)

func defaultAccessCookieMaxAge() int {
	minutes := config.Cfg.AccessTokenMinutes
	if minutes <= 0 {
		minutes = 120
	}
	return int(minutes * 60)
}

func sessionCookieMaxAge(session model.AuthSession) int {
	if session.ExpiresIn > 0 {
		return int(session.ExpiresIn)
	}
	return defaultAccessCookieMaxAge()
}

// SyncAccessTokenCookieFromBearer 已有 localStorage 会话、尚未写入 Cookie 时，在 /auth/me 等请求上补齐。
func SyncAccessTokenCookieFromBearer(w http.ResponseWriter, r *http.Request) {
	if r == nil {
		return
	}
	bearer := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if bearer == "" {
		return
	}
	middleware.SetAccessTokenCookie(w, r, bearer, defaultAccessCookieMaxAge())
}

// OKAuthSession 返回会话 JSON，并写入 HttpOnly Cookie，供浏览器直连 /api/resources 等资源路由。
func OKAuthSession(w http.ResponseWriter, r *http.Request, session model.AuthSession) {
	if token := strings.TrimSpace(session.Token); token != "" {
		middleware.SetAccessTokenCookie(w, r, token, sessionCookieMaxAge(session))
	}
	OK(w, session)
}