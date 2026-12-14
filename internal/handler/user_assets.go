package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/internal/service"
)

func UserAssets(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := service.ListCurrentUserAssets(actor, parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func SaveUserAsset(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req service.UserAssetRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	item, err := service.SaveCurrentUserAsset(actor, req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, item)
}

func DeleteUserAssets(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.IDs) == 0 {
		Fail(w, "请选择要删除的素材")
		return
	}
	if err := service.DeleteCurrentUserAssets(actor, req.IDs); err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]bool{"deleted": true})
}
