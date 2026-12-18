package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/internal/service"
)

func AdminCapabilityDefaults(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	q := r.URL.Query()
	raw, err := service.AdminDefaultCapabilityConfig(user, q.Get("protocol"), q.Get("capability"), q.Get("modelKey"))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, adminCapabilityDefaultsResponse{CapabilityConfig: json.RawMessage(raw)})
}

func AdminCapabilityTemplates(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	switch r.Method {
	case http.MethodGet:
		items, err := service.AdminListCapabilityTemplates(user, r.URL.Query().Get("capability"))
		if err != nil {
			FailError(w, err)
			return
		}
		OK(w, adminCapabilityTemplatesResponse{Templates: items})
	case http.MethodPost:
		var body service.AdminCapabilityTemplateInput
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			Fail(w, "请求体格式不正确")
			return
		}
		item, err := service.AdminCreateCapabilityTemplate(user, body)
		if err != nil {
			FailError(w, err)
			return
		}
		OK(w, item)
	default:
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
	}
}

func AdminCapabilityTemplateByID(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	switch r.Method {
	case http.MethodPatch, http.MethodPut:
		var body struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			Fail(w, "请求体格式不正确")
			return
		}
		item, err := service.AdminRenameCapabilityTemplate(user, id, body.Name)
		if err != nil {
			FailError(w, err)
			return
		}
		OK(w, item)
	case http.MethodDelete:
		if err := service.AdminDeleteCapabilityTemplate(user, id); err != nil {
			FailError(w, err)
			return
		}
		OK(w, okResponse{OK: true})
	default:
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
	}
}
