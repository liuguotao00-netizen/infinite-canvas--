package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	authsvc "mfncanvas/internal/modules/auth/service"
	"mfncanvas/internal/modules/auth/sessionhttp"
	"mfncanvas/internal/platform/config"
	platformredis "mfncanvas/internal/platform/redis"
)

func newAuthTestRequest(method, path string) *http.Request {
	request := httptest.NewRequest(method, "https://canvas.example.com"+path, nil)
	request.AddCookie(&http.Cookie{Name: sessionhttp.RefreshTokenCookieName, Value: "refresh-token"})
	return request
}

func TestAuthRefreshClassifiesCredentialVsInfrastructureErrors(t *testing.T) {
	prev := config.Cfg.PublicBaseURL
	config.Cfg.PublicBaseURL = "https://canvas.example.com"
	t.Cleanup(func() { config.Cfg.PublicBaseURL = prev })

	t.Run("credential failure clears cookies with 401", func(t *testing.T) {
		endpoints := Endpoints{AuthSmsUseCases: AuthSmsUseCases{
			RefreshSession: func(context.Context, *platformredis.Manager, string, authsvc.SessionMeta) (AuthSession, error) {
				return AuthSession{}, authsvc.NewCredentialError("登录状态已失效，请重新登录")
			},
		}}
		recorder := httptest.NewRecorder()
		endpoints.AuthRefresh(nil, recorder, newAuthTestRequest(http.MethodPost, "/api/auth/refresh"))
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
		}
		cookies := recorder.Result().Cookies()
		if len(cookies) != 2 {
			t.Fatalf("credential failure must clear both cookies, got %d", len(cookies))
		}
		for _, cookie := range cookies {
			if cookie.MaxAge >= 0 || !cookie.Secure || !cookie.HttpOnly {
				t.Fatalf("cleared cookie attributes mismatch: %+v", cookie)
			}
		}
	})

	t.Run("infrastructure failure keeps cookies and returns 5xx", func(t *testing.T) {
		endpoints := Endpoints{AuthSmsUseCases: AuthSmsUseCases{
			RefreshSession: func(context.Context, *platformredis.Manager, string, authsvc.SessionMeta) (AuthSession, error) {
				return AuthSession{}, errors.New("database unavailable")
			},
		}}
		recorder := httptest.NewRecorder()
		endpoints.AuthRefresh(nil, recorder, newAuthTestRequest(http.MethodPost, "/api/auth/refresh"))
		if recorder.Code < 500 {
			t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
		}
		if len(recorder.Result().Cookies()) != 0 {
			t.Fatalf("infrastructure failure must not clear cookies: %v", recorder.Result().Cookies())
		}
	})
}

func TestAuthLogoutRevokesAccessAndRefreshSessionAndKeepsCookiesOnFailure(t *testing.T) {
	prev := config.Cfg.PublicBaseURL
	config.Cfg.PublicBaseURL = "https://canvas.example.com"
	t.Cleanup(func() { config.Cfg.PublicBaseURL = prev })

	revokeErr := errors.New("redis unavailable")
	logoutCalls := []string{}
	endpoints := Endpoints{AuthSmsUseCases: AuthSmsUseCases{
		SessionIDFromToken: func(string) (string, bool) { return "session-access", true },
		ResolveRefreshSessionID: func(token string) (string, bool, error) {
			if token != "refresh-token" {
				t.Fatalf("unexpected refresh token %q", token)
			}
			return "session-refresh", true, nil
		},
		LogoutSession: func(_ context.Context, _ *platformredis.Manager, sessionID string) error {
			logoutCalls = append(logoutCalls, sessionID)
			return revokeErr
		},
	}}
	request := newAuthTestRequest(http.MethodPost, "/api/auth/logout")
	request.Header.Set("Authorization", "Bearer header.payload.signature")
	recorder := httptest.NewRecorder()
	endpoints.AuthLogout(nil, recorder, request)
	if recorder.Code < 500 {
		t.Fatalf("revoke failure status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if len(recorder.Result().Cookies()) != 0 {
		t.Fatal("revoke failure must keep cookies for retry")
	}

	revokeErr = nil
	endpoints.AuthSmsUseCases.LogoutSession = func(_ context.Context, _ *platformredis.Manager, sessionID string) error {
		logoutCalls = append(logoutCalls, sessionID)
		return nil
	}
	recorder = httptest.NewRecorder()
	endpoints.AuthLogout(nil, recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("logout status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if len(recorder.Result().Cookies()) != 2 {
		t.Fatalf("logout must clear both cookies, got %d", len(recorder.Result().Cookies()))
	}
	seen := map[string]bool{}
	for _, id := range logoutCalls {
		seen[id] = true
	}
	if !seen["session-access"] || !seen["session-refresh"] {
		t.Fatalf("logout revoke calls=%v want access+refresh sessions", logoutCalls)
	}

	// 凭证不存在/已失效时幂等清除 Cookie 并返回 200。
	endpoints.AuthSmsUseCases.SessionIDFromToken = func(string) (string, bool) { return "", false }
	endpoints.AuthSmsUseCases.ResolveRefreshSessionID = func(string) (string, bool, error) { return "", false, nil }
	recorder = httptest.NewRecorder()
	noCookieReq := httptest.NewRequest(http.MethodPost, "https://canvas.example.com/api/auth/logout", nil)
	endpoints.AuthLogout(nil, recorder, noCookieReq)
	if recorder.Code != http.StatusOK || len(recorder.Result().Cookies()) != 2 {
		t.Fatalf("invalid credential logout status=%d cookies=%d", recorder.Code, len(recorder.Result().Cookies()))
	}
}
