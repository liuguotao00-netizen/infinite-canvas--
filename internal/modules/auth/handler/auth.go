package auth

import (
	"mfncanvas/internal/platform/httpx"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
	"net/http"
	"strings"
)

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	DeviceID string `json:"deviceId"`
}

// Register 注册账号并写入浏览器会话 Cookie。
func (endpoints Endpoints) Register(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	var request registerAccountRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	if request.Password != request.ConfirmPassword {
		httpx.Fail(w, "两次输入的密码不一致")
		return
	}
	meta := RequestMeta(r)
	meta.DeviceID = strings.TrimSpace(kernel.FirstNonBlankRaw(request.DeviceID, meta.DeviceID))
	session, err := endpoints.AuthUseCases.RegisterAccount(r.Context(), redisManager, request.Username, request.Password, request.Phone, request.Code, strings.TrimSpace(request.SmsTicket), request.Agreed, meta)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	OKAuthSession(w, r, session)
}

// Login 用户名密码登录并写入浏览器会话 Cookie。
func (endpoints Endpoints) Login(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	var request loginRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	meta := RequestMeta(r)
	meta.DeviceID = strings.TrimSpace(kernel.FirstNonBlankRaw(request.DeviceID, meta.DeviceID))
	session, err := endpoints.AuthUseCases.LoginByPassword(r.Context(), redisManager, request.Username, request.Password, meta)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	OKAuthSession(w, r, session)
}

// AdminLogin 管理端登录：仅 admin 角色可进入管理后台。
func (endpoints Endpoints) AdminLogin(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request) {
	var request loginRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	meta := RequestMeta(r)
	session, err := endpoints.AuthUseCases.AdminLoginByPassword(r.Context(), redisManager, request.Username, request.Password, meta)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	OKAuthSession(w, r, session)
}

// CurrentUser 只读当前会话，不再在 GET 请求上补写 Cookie（Cookie 只由登录/刷新写入）。
func (endpoints Endpoints) CurrentUser(w http.ResponseWriter, r *http.Request) {
	if user, ok := endpoints.UserFromContext(r.Context()); ok && strings.TrimSpace(user.ID) != "" && user.Role != "guest" {
		httpx.OK(w, user)
		return
	}
	httpx.OK(w, endpoints.AuthUseCases.GuestUser())
}

// AdminCreditLogs 管理端查询全局积分流水。
func (endpoints Endpoints) AdminCreditLogs(w http.ResponseWriter, r *http.Request) {
	logs, err := endpoints.AuthUseCases.ListAdminWalletLedger(httpx.ParseQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, logs)
}

// AdminDeleteUser 管理端删除用户并吊销其全部会话。
func (endpoints Endpoints) AdminDeleteUser(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := endpoints.AuthUseCases.DeleteUser(r.Context(), redisManager, actor, id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}

// AdminRevokeUserSessions 管理端吊销指定用户的全部会话。
func (endpoints Endpoints) AdminRevokeUserSessions(redisManager *platformredis.Manager, w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := endpoints.AuthUseCases.AdminRevokeUserSessions(r.Context(), redisManager, actor, id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}
