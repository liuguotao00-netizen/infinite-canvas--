package storage

import (
	storagesvc "mfncanvas/internal/modules/storage/service"
	audit "mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strings"
)

// AdminUserStorageDetail 管理员查看指定用户的存储配额与赠送记录。
func (endpoints Endpoints) AdminUserStorageDetail(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := endpoints.StorageGrantsUseCases.AdminUserStorage(actor, userID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminGrantUserStorage 管理员向指定用户赠送存储扩容额度（写审计）。
func (endpoints Endpoints) AdminGrantUserStorage(w http.ResponseWriter, r *http.Request, userID string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req storagesvc.AdminStorageGrantRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	grant, err := endpoints.StorageGrantsUseCases.AdminGrantUserStorage(actor, userID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, grant)
}

// AdminRevokeUserStorageGrant 管理员撤销存储扩容赠送（写审计）。
func (endpoints Endpoints) AdminRevokeUserStorageGrant(w http.ResponseWriter, r *http.Request, grantID string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req storagesvc.RevokeStorageGrantRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	grant, err := endpoints.StorageGrantsUseCases.AdminRevokeUserStorageGrant(actor, strings.TrimSpace(grantID), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, grant)
}

// UserStorageGrants 列出当前生效的存储扩容记录。
func (endpoints Endpoints) UserStorageGrants(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	items, err := endpoints.StorageGrantsUseCases.UserStorageGrants(actor)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, items)
}

// AdminAuditEvents 管理端分页查询审计事件。
func (endpoints Endpoints) AdminAuditEvents(w http.ResponseWriter, r *http.Request) {
	query := httpx.ParseQuery(r)
	result, err := endpoints.StorageGrantsUseCases.ListAdminAuditEvents(audit.ListQuery{Keyword: query.Keyword, Page: query.Page, PageSize: query.PageSize})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}
