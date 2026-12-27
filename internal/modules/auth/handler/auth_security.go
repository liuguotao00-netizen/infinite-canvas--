package auth

import (
	"mfncanvas/internal/modules/auth/sessionhttp"
	"mfncanvas/internal/platform/httpx"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
	verifications "mfncanvas/internal/shared/verifications"
	"net/http"
	"strings"
)

type setupPasswordBody struct {
	Password        string `json:"password"`
	ConfirmPassword string `json:"confirmPassword"`
	CurrentPassword string `json:"currentPassword"`
}

type bindPhoneBody struct {
	NewPhone string `json:"newPhone"`
	NewCode  string `json:"newCode"`
	OldCode  string `json:"oldCode"`
}

type deleteAccountBody struct {
	Code     string `json:"code"`
	Password string `json:"password"`
}

type updateProfileBody struct {
	DisplayName string `json:"displayName"`
}

type sendBoundSmsBody struct {
	Scene       string `json:"scene"`
	CaptchaID   string `json:"captchaId"`
	CaptchaCode string `json:"captchaCode"`
	DeviceID    string `json:"deviceId"`
}

// AuthSendBoundSms 向已登录用户绑定的手机号发送验证码。
func (endpoints Endpoints) AuthSendBoundSms(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return
	}
	var body sendBoundSmsBody
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	scene := verifications.VerificationScene(strings.TrimSpace(body.Scene))
	if !endpoints.AuthSmsUseCases.ValidVerificationScene(scene) {
		httpx.Fail(w, "无效的验证码场景")
		return
	}
	meta := RequestMeta(r)
	meta.DeviceID = strings.TrimSpace(kernel.FirstNonBlankRaw(body.DeviceID, meta.DeviceID))
	requestID, retryAfter, err := endpoints.AuthSecurityUseCases.SendSmsCodeToBoundUser(r.Context(), redisManager, user.ID, scene, body.CaptchaID, body.CaptchaCode, meta)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, smsSendResponse{RequestID: requestID, RetryAfterSeconds: retryAfter})
}

// AuthSetupPassword 当前用户设置/修改密码。
func (endpoints Endpoints) AuthSetupPassword(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return
	}
	var body setupPasswordBody
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	if body.Password != body.ConfirmPassword {
		httpx.FailError(w, kernel.NewBusinessError(kernel.ReasonPasswordMismatch, "两次输入的密码不一致"))
		return
	}
	token, _, _ := sessionhttp.ParseRequestToken(r)
	sessionID, _ := endpoints.AuthSecurityUseCases.SessionIDFromToken(token)
	if err := endpoints.AuthSecurityUseCases.SetupPassword(r.Context(), redisManager, user.ID, body.Password, body.CurrentPassword, sessionID); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}

// AuthBindPhone 当前用户绑定/换绑手机号。
func (endpoints Endpoints) AuthBindPhone(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return
	}
	var body bindPhoneBody
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	token, _, _ := sessionhttp.ParseRequestToken(r)
	sessionID, _ := endpoints.AuthSecurityUseCases.SessionIDFromToken(token)
	if err := endpoints.AuthSecurityUseCases.BindPhone(r.Context(), redisManager, user.ID, body.NewPhone, body.NewCode, body.OldCode, sessionID); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}

// AuthDeleteAccount 当前用户注销账号（已绑手机需短信验证码，未绑手机需当前密码）。
func (endpoints Endpoints) AuthDeleteAccount(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return
	}
	var body deleteAccountBody
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	if err := endpoints.AuthSecurityUseCases.DeleteAccount(r.Context(), redisManager, user.ID, body.Code, body.Password); err != nil {
		httpx.FailError(w, err)
		return
	}
	// 账号已注销、会话全部吊销，同时清理浏览器 Cookie。
	sessionhttp.ClearAuthCookies(w, r)
	httpx.OK(w, true)
}

// AuthUpdateProfile 当前用户自助修改展示昵称（允许重名，不修改登录 username）。
func (endpoints Endpoints) AuthUpdateProfile(w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return
	}
	var body updateProfileBody
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	updated, err := endpoints.AuthSecurityUseCases.UpdateProfile(r.Context(), user.ID, body.DisplayName)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, updated)
}

// AuthSessions 列出当前用户的全部活跃会话设备。
func (endpoints Endpoints) AuthSessions(w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return
	}
	token, _, _ := sessionhttp.ParseRequestToken(r)
	sessionID, _ := endpoints.AuthSecurityUseCases.SessionIDFromToken(token)
	sessions, err := endpoints.AuthSecurityUseCases.ListSessions(r.Context(), user.ID, sessionID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, sessions)
}

// AuthRevokeSession 吊销指定会话。
func (endpoints Endpoints) AuthRevokeSession(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request, sessionID string) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return
	}
	if err := endpoints.AuthSecurityUseCases.RevokeSession(r.Context(), redisManager, user.ID, sessionID); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}

// AuthRevokeOtherSessions 吊销除当前会话外的其他会话。
func (endpoints Endpoints) AuthRevokeOtherSessions(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录"))
		return
	}
	token, _, _ := sessionhttp.ParseRequestToken(r)
	sessionID, _ := endpoints.AuthSecurityUseCases.SessionIDFromToken(token)
	if err := endpoints.AuthSecurityUseCases.RevokeUserSessions(r.Context(), redisManager, user.ID, sessionID); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}
