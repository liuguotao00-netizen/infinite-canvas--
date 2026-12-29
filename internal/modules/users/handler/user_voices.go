package users

import (
	"net/http"

	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/httpx"
)

// UserVoices 查询当前用户的个人音色库列表。
func (endpoints Endpoints) UserVoices(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	items, err := endpoints.UserVoicesUseCases.ListUserVoices(r.Context(), actor)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, userVoicesResponse{Voices: items})
}

// CreateUserVoice 新建当前用户的个人音色记录（收藏渠道音色 / 文字设计音色 / 参考录音克隆音色）。
func (endpoints Endpoints) CreateUserVoice(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req usersdto.CreateUserVoiceRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	voice, err := endpoints.UserVoicesUseCases.CreateUserVoice(r.Context(), actor, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, userVoiceResponse{Voice: voice})
}

// UpdateUserVoice 局部更新当前用户的指定个人音色记录。
func (endpoints Endpoints) UpdateUserVoice(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req usersdto.UpdateUserVoiceRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	voice, err := endpoints.UserVoicesUseCases.UpdateUserVoice(r.Context(), actor, id, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, userVoiceResponse{Voice: voice})
}

// DeleteUserVoice 删除当前用户的指定个人音色记录。
func (endpoints Endpoints) DeleteUserVoice(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := endpoints.UserVoicesUseCases.DeleteUserVoice(r.Context(), actor, id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, deletedResponse{Deleted: true})
}
