package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/internal/service"
)

func AdminUserGroups(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := service.ListUserGroups(actor)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminCreateUserGroup(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req service.UserGroupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	view, err := service.CreateUserGroup(actor, req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, view)
}

func AdminUpdateUserGroup(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req service.UserGroupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	view, err := service.UpdateUserGroup(actor, id, req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, view)
}

func AdminDeleteUserGroup(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := service.DeleteUserGroup(actor, id); err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]bool{"deleted": true})
}
