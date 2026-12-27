package auth

import (
	"mfncanvas/internal/modules/auth/sessionhttp"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strings"
)

func defaultAccessCookieMaxAge() int {
	minutes := config.Cfg.AccessTokenMinutes
	if minutes <= 0 {
		minutes = 120
	}
	return int(minutes * 60)
}

func refreshCookieMaxAge() int {
	days := config.Cfg.RefreshTokenDays
	if days <= 0 {
		days = 30
	}
	return int(days * 86400)
}

func sessionCookieMaxAge(session usersdto.AuthSession) int {
	if session.ExpiresIn > 0 {
		return int(session.ExpiresIn)
	}
	return defaultAccessCookieMaxAge()
}

// OKAuthSession 是浏览器认证端点的统一出口：
// 只写 HttpOnly access/refresh Cookie，响应体仅返回用户 DTO，绝不把 token 暴露给前端脚本。
func OKAuthSession(w http.ResponseWriter, r *http.Request, session usersdto.AuthSession) {
	sessionhttp.SetAuthCookies(w, r,
		strings.TrimSpace(session.Token),
		strings.TrimSpace(session.RefreshToken),
		sessionCookieMaxAge(session),
		refreshCookieMaxAge(),
	)
	httpx.OK(w, session.User)
}

// machineTokenResponse 是机器 Bearer 端点的显式响应 DTO；永不设置 Cookie。
type machineTokenResponse struct {
	AccessToken  string   `json:"accessToken"`
	RefreshToken string   `json:"refreshToken"`
	ExpiresIn    int64    `json:"expiresIn"`
	User         AuthUser `json:"user"`
}

func OKMachineSession(w http.ResponseWriter, session usersdto.AuthSession) {
	httpx.OK(w, machineTokenResponse{
		AccessToken:  session.Token,
		RefreshToken: session.RefreshToken,
		ExpiresIn:    session.ExpiresIn,
		User:         session.User,
	})
}
