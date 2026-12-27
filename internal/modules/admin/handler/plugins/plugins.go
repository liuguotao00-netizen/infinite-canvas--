package plugins

import (
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

func (endpoints Endpoints) AdminListPlugins(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.PluginsUseCases.AdminListPlugins()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) AdminSetPluginAvailability(w http.ResponseWriter, r *http.Request, pluginID string) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	var body struct {
		Available bool `json:"available"`
	}
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	state, err := endpoints.PluginsUseCases.AdminSetPluginPlatformAvailability(user.Actor(), pluginID, body.Available)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, adminPluginStateResponse{State: state})
}
