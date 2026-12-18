package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/internal/service"
)

func AdminListPlugins(w http.ResponseWriter, r *http.Request) {
	result, err := service.AdminListPlugins()
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSetPluginAvailability(w http.ResponseWriter, r *http.Request, pluginID string) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	var body struct {
		Available bool `json:"available"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求体格式不正确")
		return
	}
	state, err := service.AdminSetPluginPlatformAvailability(user, pluginID, body.Available)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, adminPluginStateResponse{State: state})
}
