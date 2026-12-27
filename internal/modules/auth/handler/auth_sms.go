package auth

import (
	authdto "mfncanvas/internal/modules/auth/dto"
	authservice "mfncanvas/internal/modules/auth/service"
	"mfncanvas/internal/modules/auth/sessionhttp"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/httpx"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
	verifications "mfncanvas/internal/shared/verifications"
	"net/http"
	"strings"
)

type sendSmsRequest struct {
	Phone       string `json:"phone"`
	Scene       string `json:"scene"`
	CaptchaID   string `json:"captchaId"`
	CaptchaCode string `json:"captchaCode"`
	DeviceID    string `json:"deviceId"`
}

type smsLoginRequest struct {
	Phone    string `json:"phone"`
	Code     string `json:"code"`
	DeviceID string `json:"deviceId"`
}

type registerAccountRequest struct {
	Username        string `json:"username"`
	Password        string `json:"password"`
	Phone           string `json:"phone"`
	Code            string `json:"code"`
	SmsTicket       string `json:"smsTicket"`
	Agreed          bool   `json:"agreed"`
	ConfirmPassword string `json:"confirmPassword"`
	DeviceID        string `json:"deviceId"`
}

type resetPasswordRequest struct {
	Phone           string `json:"phone"`
	Code            string `json:"code"`
	SmsTicket       string `json:"smsTicket"`
	NewPassword     string `json:"newPassword"`
	ConfirmPassword string `json:"confirmPassword"`
	DeviceID        string `json:"deviceId"`
}

type smsVerifyRequest struct {
	Phone    string `json:"phone"`
	Scene    string `json:"scene"`
	Code     string `json:"code"`
	DeviceID string `json:"deviceId"`
}

// AuthCaptcha 生成图文验证码。
func (endpoints Endpoints) AuthCaptcha(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	scene := verifications.VerificationScene(r.URL.Query().Get("scene"))
	if scene == "" {
		scene = "login"
	}
	if !endpoints.AuthSmsUseCases.ValidVerificationScene(scene) {
		httpx.Fail(w, "无效的验证码场景")
		return
	}
	id, image, expiresIn, err := authservice.CreateCaptchaContext(r.Context(), redisManager, scene)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, captchaResponse{ID: id, Image: image, ExpiresIn: expiresIn})
}

// AuthSendSms 发送短信验证码（含人机验证码与频控）。
func (endpoints Endpoints) AuthSendSms(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	var request sendSmsRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	scene := verifications.VerificationScene(strings.TrimSpace(request.Scene))
	if !endpoints.AuthSmsUseCases.ValidVerificationScene(scene) {
		httpx.Fail(w, "无效的验证码场景")
		return
	}
	meta := RequestMeta(r)
	meta.DeviceID = strings.TrimSpace(kernel.FirstNonBlankRaw(request.DeviceID, meta.DeviceID))
	requestID, retryAfter, err := endpoints.AuthSmsUseCases.SendSmsCode(r.Context(), redisManager, scene, request.Phone, request.CaptchaID, request.CaptchaCode, meta)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, smsSendResponse{RequestID: requestID, RetryAfterSeconds: retryAfter})
}

// AuthSmsVerify 校验短信验证码并签发一次性 smsTicket。
func (endpoints Endpoints) AuthSmsVerify(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	var request smsVerifyRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	scene := verifications.VerificationScene(strings.TrimSpace(request.Scene))
	if !endpoints.AuthSmsUseCases.ValidVerificationScene(scene) {
		httpx.Fail(w, "无效的验证码场景")
		return
	}
	meta := RequestMeta(r)
	meta.DeviceID = strings.TrimSpace(kernel.FirstNonBlankRaw(request.DeviceID, meta.DeviceID))
	ticket, expiresIn, err := endpoints.AuthSmsUseCases.VerifySmsAndIssueTicket(r.Context(), redisManager, scene, request.Phone, request.Code, meta)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, smsTicketResponse{SmsTicket: ticket, ExpiresInSeconds: expiresIn})
}

// AuthSmsLogin 短信验证码登录并写入浏览器会话 Cookie。
func (endpoints Endpoints) AuthSmsLogin(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	var request smsLoginRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	meta := RequestMeta(r)
	meta.DeviceID = strings.TrimSpace(kernel.FirstNonBlankRaw(request.DeviceID, meta.DeviceID))
	session, err := endpoints.AuthSmsUseCases.LoginBySms(r.Context(), redisManager, request.Phone, request.Code, meta)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	OKAuthSession(w, r, session)
}

// AuthPasswordReset 通过短信验证码或 smsTicket 重置密码。
func (endpoints Endpoints) AuthPasswordReset(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	var request resetPasswordRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	if request.NewPassword != request.ConfirmPassword {
		httpx.FailError(w, kernel.NewBusinessError(kernel.ReasonPasswordMismatch, "两次输入的密码不一致"))
		return
	}
	meta := RequestMeta(r)
	meta.DeviceID = strings.TrimSpace(kernel.FirstNonBlankRaw(request.DeviceID, meta.DeviceID))
	if err := endpoints.AuthSmsUseCases.ResetPassword(r.Context(), redisManager, request.Phone, request.Code, strings.TrimSpace(request.SmsTicket), request.NewPassword, meta); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}

// AuthRefresh 是浏览器刷新端点：refresh token 只从 /api/auth 作用域的 HttpOnly Cookie 读取，
// 成功后轮换并重写两枚 Cookie，响应体仅返回用户 DTO。
// 仅认证凭证失败时清除 Cookie 并返回 401；数据库/Redis 等基础设施失败返回 5xx 且保留 Cookie。
func (endpoints Endpoints) AuthRefresh(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	var request struct {
		DeviceID string `json:"deviceId"`
	}
	if err := httpx.DecodeOptionalJSON(w, r, &request); err != nil {
		return
	}
	refreshToken := ""
	if cookie, err := r.Cookie(sessionhttp.RefreshTokenCookieName); err == nil && cookie != nil {
		refreshToken = strings.TrimSpace(cookie.Value)
	}
	meta := RequestMeta(r)
	meta.DeviceID = strings.TrimSpace(kernel.FirstNonBlankRaw(request.DeviceID, meta.DeviceID))
	session, err := endpoints.AuthSmsUseCases.RefreshSession(r.Context(), redisManager, refreshToken, meta)
	if err != nil {
		if authservice.IsCredentialError(err) {
			sessionhttp.ClearAuthCookies(w, r)
			httpx.FailError(w, unauthorizedRefreshError())
			return
		}
		httpx.FailError(w, err)
		return
	}
	OKAuthSession(w, r, session)
}

// AuthLogout 幂等清理浏览器会话：
// 先解析 access token 与 refresh Cookie 得到需要撤销的会话；
// 撤销基础设施失败返回 5xx 且保留 Cookie 供重试；凭证不存在/已失效时清除两枚 Cookie 并返回 200。
func (endpoints Endpoints) AuthLogout(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	sessionIDs := make([]string, 0, 2)
	if token, _, err := sessionhttp.ParseRequestToken(r); err == nil && token != "" {
		if sessionID, ok := endpoints.AuthSmsUseCases.SessionIDFromToken(token); ok && sessionID != "" {
			sessionIDs = append(sessionIDs, sessionID)
		}
	}
	if cookie, err := r.Cookie(sessionhttp.RefreshTokenCookieName); err == nil && cookie != nil && strings.TrimSpace(cookie.Value) != "" {
		if endpoints.AuthSmsUseCases.ResolveRefreshSessionID == nil {
			httpx.FailError(w, kernel.NewAppError(http.StatusServiceUnavailable, "会话撤销能力未配置"))
			return
		}
		sessionID, found, resolveErr := endpoints.AuthSmsUseCases.ResolveRefreshSessionID(cookie.Value)
		if resolveErr != nil {
			httpx.FailError(w, resolveErr)
			return
		}
		if found && sessionID != "" {
			sessionIDs = append(sessionIDs, sessionID)
		}
	}
	seen := map[string]bool{}
	for _, sessionID := range sessionIDs {
		if seen[sessionID] {
			continue
		}
		seen[sessionID] = true
		if err := endpoints.AuthSmsUseCases.LogoutSession(r.Context(), redisManager, sessionID); err != nil {
			httpx.FailError(w, err)
			return
		}
	}
	sessionhttp.ClearAuthCookies(w, r)
	httpx.OK(w, true)
}

// AuthSmsStatus 查询短信发送记录状态。
// 该接口对匿名客户端开放，严禁回显第三方短信厂商原始 LastError，失败时仅返回脱敏通用提示。
func (endpoints Endpoints) AuthSmsStatus(w http.ResponseWriter, r *http.Request) {
	requestID := strings.TrimSpace(r.URL.Query().Get("requestId"))
	if requestID == "" {
		httpx.Fail(w, "发送记录不存在")
		return
	}
	record, ok, err := endpoints.AuthSmsUseCases.SmsSendRecordByRequestID(requestID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if !ok {
		httpx.Fail(w, "发送记录不存在")
		return
	}
	publicErr := ""
	if record.Status == authdto.SmsSendStatusFailed {
		publicErr = "短信发送失败，请稍后重试"
	}
	httpx.OK(w, smsStatusResponse{
		RequestID: record.RequestID,
		Status:    string(record.Status),
		Error:     publicErr,
	})
}

// unauthorizedRefreshError 统一 refresh 失败语义为 401，不把内部错误细节暴露给客户端。
func unauthorizedRefreshError() error {
	err := kernel.NewAppError(http.StatusUnauthorized, "登录状态已失效，请重新登录")
	err.Reason = kernel.ReasonUnauthorized
	return err
}

type machineTokenRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Phone    string `json:"phone"`
	Code     string `json:"code"`
	DeviceID string `json:"deviceId"`
}

// AuthToken 是机器 Bearer 端点：凭据或短信换取 token，永不读写 Cookie。
func (endpoints Endpoints) AuthToken(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	var request machineTokenRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	meta := RequestMeta(r)
	meta.DeviceID = strings.TrimSpace(kernel.FirstNonBlankRaw(request.DeviceID, meta.DeviceID))
	var (
		session usersdto.AuthSession
		err     error
	)
	switch {
	case strings.TrimSpace(request.Username) != "":
		session, err = endpoints.AuthSmsUseCases.LoginByPassword(r.Context(), redisManager, request.Username, request.Password, meta)
	case strings.TrimSpace(request.Phone) != "":
		session, err = endpoints.AuthSmsUseCases.LoginBySms(r.Context(), redisManager, request.Phone, request.Code, meta)
	default:
		if _, cookieErr := r.Cookie(sessionhttp.AccessTokenCookieName); cookieErr == nil {
			httpx.FailError(w, unauthorizedRefreshError())
			return
		}
		httpx.Fail(w, "缺少登录凭据")
		return
	}
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	OKMachineSession(w, session)
}

type machineRefreshRequest struct {
	RefreshToken string `json:"refreshToken"`
	DeviceID     string `json:"deviceId"`
}

// AuthTokenRefresh 是机器刷新端点：只从 body 读取 refreshToken，响应新 token 对，永不设置 Cookie。
func (endpoints Endpoints) AuthTokenRefresh(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	var request machineRefreshRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	meta := RequestMeta(r)
	meta.DeviceID = strings.TrimSpace(kernel.FirstNonBlankRaw(request.DeviceID, meta.DeviceID))
	session, err := endpoints.AuthSmsUseCases.RefreshSession(r.Context(), redisManager, request.RefreshToken, meta)
	if err != nil {
		if authservice.IsCredentialError(err) {
			httpx.FailError(w, unauthorizedRefreshError())
			return
		}
		httpx.FailError(w, err)
		return
	}
	OKMachineSession(w, session)
}

// AuthTokenRevoke 是机器撤销端点：仅接受 Bearer 认证（Cookie-only 返回 401），撤销当前会话。
func (endpoints Endpoints) AuthTokenRevoke(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	token, source, err := sessionhttp.ParseRequestToken(r)
	if err != nil || source != sessionhttp.TokenSourceBearer || token == "" {
		httpx.FailError(w, unauthorizedRefreshError())
		return
	}
	sessionID, ok := endpoints.AuthSmsUseCases.SessionIDFromToken(token)
	if !ok {
		httpx.FailError(w, unauthorizedRefreshError())
		return
	}
	if err := endpoints.AuthSmsUseCases.LogoutSession(r.Context(), redisManager, sessionID); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}
