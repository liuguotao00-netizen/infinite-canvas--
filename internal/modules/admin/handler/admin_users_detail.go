package admin

import (
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

// AdminUsers 管理端分页查询用户列表（用户与 typed credits 投影）。
func (endpoints Endpoints) AdminUsers(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := endpoints.AdminUsersDetailUseCases.AdminListUsers(actor.Actor(), httpx.ParseQuery(r), r.URL.Query().Get("role"), r.URL.Query().Get("group"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSaveUser 管理端新建或更新用户（严格白名单请求 DTO）。
func (endpoints Endpoints) AdminSaveUser(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var request AdminUserSaveRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	user, err := endpoints.AdminUsersDetailUseCases.AdminSaveUser(r.Context(), actor.Actor(), request)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, user)
}

func (endpoints Endpoints) AdminUserDetail(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := endpoints.AdminUsersDetailUseCases.AdminUserDetail(r.Context(), actor.Actor(), userID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) AdminBulkDisableUsers(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	result, err := endpoints.AdminUsersDetailUseCases.AdminBulkDisableUsers(r.Context(), actor.Actor(), req.IDs)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) AdminUserLedger(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := endpoints.AdminUsersDetailUseCases.AdminUserLedger(actor.Actor(), userID, httpx.ParseQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) AdminUserTasks(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := endpoints.AdminUsersDetailUseCases.AdminUserTasks(actor.Actor(), userID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) AdminUserAuditEvents(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := endpoints.AdminUsersDetailUseCases.AdminUserAuditEvents(r.Context(), actor.Actor(), userID, httpx.ParseQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}
