package users

import (
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

// AdminUserGroups 列出全部用户分组。
func (endpoints Endpoints) AdminUserGroups(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := endpoints.UserGroupsUseCases.ListUserGroups(actor.Actor())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminCreateUserGroup 新建用户分组。
func (endpoints Endpoints) AdminCreateUserGroup(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req userssvc.UserGroupRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	view, err := endpoints.UserGroupsUseCases.CreateUserGroup(actor.Actor(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, view)
}

// AdminUpdateUserGroup 更新指定用户分组。
func (endpoints Endpoints) AdminUpdateUserGroup(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req userssvc.UserGroupRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	view, err := endpoints.UserGroupsUseCases.UpdateUserGroup(actor.Actor(), id, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, view)
}

// AdminDeleteUserGroup 删除指定用户分组。
func (endpoints Endpoints) AdminDeleteUserGroup(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := endpoints.UserGroupsUseCases.DeleteUserGroup(actor.Actor(), id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, deletedResponse{Deleted: true})
}
