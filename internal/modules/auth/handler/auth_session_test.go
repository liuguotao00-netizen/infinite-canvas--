package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	authdto "mfncanvas/internal/modules/auth/dto"
	authsvc "mfncanvas/internal/modules/auth/service"
	"mfncanvas/internal/modules/auth/sessionhttp"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/config"
	kernel "mfncanvas/internal/platform/kernel"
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
			RefreshSession: func(context.Context, *platformredis.Manager, string, authsvc.SessionMeta) (usersdto.AuthSession, error) {
				return usersdto.AuthSession{}, authsvc.NewCredentialError("登录状态已失效，请重新登录")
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
			RefreshSession: func(context.Context, *platformredis.Manager, string, authsvc.SessionMeta) (usersdto.AuthSession, error) {
				return usersdto.AuthSession{}, errors.New("database unavailable")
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

func TestAuthPasswordErrorReasons(t *testing.T) {
	decodeErr := func(t *testing.T, recorder *httptest.ResponseRecorder) (int, string) {
		t.Helper()
		var body struct {
			Code   int    `json:"code"`
			Reason string `json:"reason"`
			Msg    string `json:"msg"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode body=%s err=%v", recorder.Body.String(), err)
		}
		return recorder.Code, body.Reason
	}

	t.Run("reset password mismatch returns 400 password_mismatch", func(t *testing.T) {
		endpoints := Endpoints{}
		req := httptest.NewRequest(http.MethodPost, "/api/auth/password/reset", strings.NewReader(`{"phone":"13800138000","newPassword":"Password123","confirmPassword":"Password456"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		endpoints.AuthPasswordReset(nil, rec, req)
		status, reason := decodeErr(t, rec)
		if status != http.StatusBadRequest || reason != string(kernel.ReasonPasswordMismatch) {
			t.Fatalf("status=%d reason=%q want 400/%q", status, reason, kernel.ReasonPasswordMismatch)
		}
	})

	t.Run("register password mismatch returns 400 password_mismatch", func(t *testing.T) {
		endpoints := Endpoints{}
		req := httptest.NewRequest(http.MethodPost, "/api/auth/register", strings.NewReader(`{"username":"tester","password":"Password123","confirmPassword":"Password456","agreed":true}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		endpoints.Register(nil, rec, req)
		status, reason := decodeErr(t, rec)
		if status != http.StatusBadRequest || reason != string(kernel.ReasonPasswordMismatch) {
			t.Fatalf("status=%d reason=%q want 400/%q", status, reason, kernel.ReasonPasswordMismatch)
		}
	})

	t.Run("setup password mismatch returns 400 password_mismatch", func(t *testing.T) {
		endpoints := Endpoints{
			UserFromContext: func(context.Context) (AuthUser, bool) {
				return AuthUser{ID: "u1", Username: "tester", Role: "user"}, true
			},
		}
		req := httptest.NewRequest(http.MethodPost, "/api/auth/password", strings.NewReader(`{"password":"Password123","confirmPassword":"Password456"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		endpoints.AuthSetupPassword(nil, rec, req)
		status, reason := decodeErr(t, rec)
		if status != http.StatusBadRequest || reason != string(kernel.ReasonPasswordMismatch) {
			t.Fatalf("status=%d reason=%q want 400/%q", status, reason, kernel.ReasonPasswordMismatch)
		}
	})

	t.Run("reset weak password returns 400 invalid_password", func(t *testing.T) {
		endpoints := Endpoints{
			AuthSmsUseCases: AuthSmsUseCases{
				ResetPassword: func(_ context.Context, _ *platformredis.Manager, _, _, _, newPassword string, _ authsvc.SessionMeta) error {
					return authsvc.ValidatePassword(newPassword)
				},
			},
		}
		req := httptest.NewRequest(http.MethodPost, "/api/auth/password/reset", strings.NewReader(`{"phone":"13800138000","newPassword":"weak","confirmPassword":"weak"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		endpoints.AuthPasswordReset(nil, rec, req)
		status, reason := decodeErr(t, rec)
		if status != http.StatusBadRequest || reason != string(kernel.ReasonInvalidPassword) {
			t.Fatalf("status=%d reason=%q want 400/%q", status, reason, kernel.ReasonInvalidPassword)
		}
	})
}

func TestAuthSmsStatusRedactsVendorLastError(t *testing.T) {
	endpoints := Endpoints{
		AuthSmsUseCases: AuthSmsUseCases{
			SmsSendRecordByRequestID: func(requestID string) (authdto.SmsSendRecord, bool, error) {
				switch requestID {
				case "req-fail":
					return authdto.SmsSendRecord{
						RequestID: "req-fail",
						Status:    authdto.SmsSendStatusFailed,
						LastError: "Aliyun SDK error: InvalidAccessKeyId.NotFound LTAI5tXXXX balance=0",
					}, true, nil
				case "req-sent":
					return authdto.SmsSendRecord{
						RequestID: "req-sent",
						Status:    authdto.SmsSendStatusSent,
						LastError: "stale internal debug trace",
					}, true, nil
				default:
					return authdto.SmsSendRecord{}, false, nil
				}
			},
		},
	}

	// 失败记录不得向匿名调用方回显原始第三方短信错误详情，仅返回通用安全提示。
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/auth/sms/status?requestId=req-fail", nil)
	endpoints.AuthSmsStatus(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var failResp struct {
		Data smsStatusResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &failResp); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(failResp.Data.Error, "Aliyun") || strings.Contains(failResp.Data.Error, "LTAI") {
		t.Fatalf("raw vendor error leaked in /api/auth/sms/status: %q", failResp.Data.Error)
	}
	if failResp.Data.Error != "短信发送失败，请稍后重试" {
		t.Fatalf("expected generic error message, got %q", failResp.Data.Error)
	}

	// 成功记录 Error 字段必须为空。
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/auth/sms/status?requestId=req-sent", nil)
	endpoints.AuthSmsStatus(rec, req)
	var sentResp struct {
		Data smsStatusResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sentResp); err != nil {
		t.Fatal(err)
	}
	if sentResp.Data.Error != "" {
		t.Fatalf("non-failed status must return empty error, got %q", sentResp.Data.Error)
	}
}

func TestAuthDeleteAccountAcceptsCodeOrPasswordAndClearsCookies(t *testing.T) {
	prev := config.Cfg.PublicBaseURL
	config.Cfg.PublicBaseURL = "https://canvas.example.com"
	t.Cleanup(func() { config.Cfg.PublicBaseURL = prev })

	var gotUserID, gotCode, gotPassword string
	endpoints := Endpoints{
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return AuthUser{ID: "u-del", Username: "alice", Role: "user"}, true
		},
		AuthSecurityUseCases: AuthSecurityUseCases{
			DeleteAccount: func(_ context.Context, _ *platformredis.Manager, userID string, code string, password string) error {
				gotUserID, gotCode, gotPassword = userID, code, password
				return nil
			},
		},
	}

	// 1. 无手机账号提交 password 注销。
	req := httptest.NewRequest(http.MethodPost, "https://canvas.example.com/api/auth/account/delete", strings.NewReader(`{"password":"Secret12345!"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	endpoints.AuthDeleteAccount(nil, rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if gotUserID != "u-del" || gotCode != "" || gotPassword != "Secret12345!" {
		t.Fatalf("unexpected args: user=%q code=%q password=%q", gotUserID, gotCode, gotPassword)
	}
	if len(rec.Result().Cookies()) != 2 {
		t.Fatalf("expected 2 cleared auth cookies, got %d", len(rec.Result().Cookies()))
	}

	// 2. 有手机账号提交 code 注销。
	req = httptest.NewRequest(http.MethodPost, "https://canvas.example.com/api/auth/account/delete", strings.NewReader(`{"code":"123456"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	endpoints.AuthDeleteAccount(nil, rec, req)
	if rec.Code != http.StatusOK || gotCode != "123456" || gotPassword != "" {
		t.Fatalf("status=%d code=%q password=%q", rec.Code, gotCode, gotPassword)
	}
}

func TestAuthUpdateProfileHandler(t *testing.T) {
	// 1. 未登录返回 401。
	unauth := Endpoints{
		UserFromContext: func(context.Context) (AuthUser, bool) { return AuthUser{}, false },
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, "/api/auth/profile", strings.NewReader(`{"displayName":"新昵称"}`))
	req.Header.Set("Content-Type", "application/json")
	unauth.AuthUpdateProfile(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. 合法请求透传 displayName 并返回更新后的用户 DTO。
	var gotUserID, gotDisplayName string
	endpoints := Endpoints{
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return AuthUser{ID: "u-1", Username: "alice", Role: "user"}, true
		},
		AuthSecurityUseCases: AuthSecurityUseCases{
			UpdateProfile: func(_ context.Context, userID string, displayName string) (AuthUser, error) {
				gotUserID, gotDisplayName = userID, displayName
				return AuthUser{ID: userID, Username: "alice", DisplayName: strings.TrimSpace(displayName), Role: "user"}, nil
			},
		},
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "/api/auth/profile", strings.NewReader(`{"displayName":"画布创作者"}`))
	req.Header.Set("Content-Type", "application/json")
	endpoints.AuthUpdateProfile(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if gotUserID != "u-1" || gotDisplayName != "画布创作者" {
		t.Fatalf("unexpected args: user=%q displayName=%q", gotUserID, gotDisplayName)
	}
	var env struct {
		Code int      `json:"code"`
		Data AuthUser `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Code != 0 || env.Data.DisplayName != "画布创作者" || env.Data.Username != "alice" {
		t.Fatalf("unexpected response data: %+v", env)
	}

	// 3. 未知字段被 httpx.DecodeJSON 严格拒绝（禁止偷偷修改 username）。
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "/api/auth/profile", strings.NewReader(`{"displayName":"ok","username":"hacked"}`))
	req.Header.Set("Content-Type", "application/json")
	endpoints.AuthUpdateProfile(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field must return 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}
