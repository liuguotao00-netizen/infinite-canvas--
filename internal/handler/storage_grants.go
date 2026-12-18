package handler

import (
	"encoding/json"
	"mfncanvas/internal/service/audit"
	"net/http"

	"mfncanvas/internal/service"
)

func AdminUserStorageDetail(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := service.AdminUserStorage(actor, userID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminGrantUserStorage(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req service.AdminStorageGrantRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	grant, err := service.AdminGrantUserStorage(actor, userID, req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, grant)
}

func AdminRevokeUserStorageGrant(w http.ResponseWriter, r *http.Request, grantID string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req service.RevokeStorageGrantRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	grant, err := service.AdminRevokeUserStorageGrant(actor, grantID, req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, grant)
}

func UserStorageGrants(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	items, err := service.UserStorageGrants(actor)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, items)
}

func AdminAuditEvents(w http.ResponseWriter, r *http.Request) {
	result, err := audit.ListAdminAuditEvents(parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}
