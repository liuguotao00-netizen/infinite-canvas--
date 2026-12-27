package admin

import (
	"encoding/json"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strings"
)

// AdminCapabilityDefaults 返回指定协议/能力/模型键的默认能力配置。
func (endpoints Endpoints) AdminCapabilityDefaults(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	q := r.URL.Query()
	raw, err := endpoints.AdminCapabilityTemplatesUseCases.AdminDefaultCapabilityConfig(user.Actor(), q.Get("protocol"), q.Get("capability"), q.Get("modelKey"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, adminCapabilityDefaultsResponse{CapabilityConfig: json.RawMessage(raw)})
}

// AdminCapabilityTemplates 列表/新建能力模板。
func (endpoints Endpoints) AdminCapabilityTemplates(w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	switch r.Method {
	case http.MethodGet:
		items, err := endpoints.AdminCapabilityTemplatesUseCases.AdminListCapabilityTemplates(user.Actor(), r.URL.Query().Get("capability"))
		if err != nil {
			httpx.FailError(w, err)
			return
		}
		httpx.OK(w, adminCapabilityTemplatesResponse{Templates: items})
	case http.MethodPost:
		var body channelssvc.AdminCapabilityTemplateInput
		if err := httpx.DecodeJSON(w, r, &body); err != nil {
			return
		}
		item, err := endpoints.AdminCapabilityTemplatesUseCases.AdminCreateCapabilityTemplate(user.Actor(), body)
		if err != nil {
			httpx.FailError(w, err)
			return
		}
		httpx.OK(w, item)
	default:
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
	}
}

// AdminCapabilityTemplateByID 按 ID 重命名或删除能力模板。
func (endpoints Endpoints) AdminCapabilityTemplateByID(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	switch r.Method {
	case http.MethodPatch, http.MethodPut:
		var body struct {
			Name string `json:"name"`
		}
		if err := httpx.DecodeJSON(w, r, &body); err != nil {
			return
		}
		item, err := endpoints.AdminCapabilityTemplatesUseCases.AdminRenameCapabilityTemplate(user.Actor(), strings.TrimSpace(id), body.Name)
		if err != nil {
			httpx.FailError(w, err)
			return
		}
		httpx.OK(w, item)
	case http.MethodDelete:
		if err := endpoints.AdminCapabilityTemplatesUseCases.AdminDeleteCapabilityTemplate(user.Actor(), strings.TrimSpace(id)); err != nil {
			httpx.FailError(w, err)
			return
		}
		httpx.OK(w, okResponse{OK: true})
	default:
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
	}
}
