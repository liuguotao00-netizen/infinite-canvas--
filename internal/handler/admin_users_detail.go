package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/internal/service"
)

func AdminUserDetail(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := service.AdminUserDetail(actor, userID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminBulkDisableUsers(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	result, err := service.AdminBulkDisableUsers(actor, req.IDs)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminUserLedger(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := service.AdminUserLedger(actor, userID, parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminUserTasks(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := service.AdminUserTasks(actor, userID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminUserAuditEvents(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := service.AdminUserAuditEvents(actor, userID, parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}
