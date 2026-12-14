package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"mfncanvas/internal/service"
)

func PublicTopupProducts(w http.ResponseWriter, r *http.Request) {
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	items, err := service.ListPublicTopupProducts(kind)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, items)
}

func AdminTopupProducts(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	items, err := service.AdminListTopupProducts(actor, kind)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, items)
}

func AdminSaveTopupProduct(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req service.TopupProductRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	item, err := service.AdminSaveTopupProduct(actor, req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, item)
}

func AdminDeleteTopupProduct(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := service.AdminDeleteTopupProduct(actor, id); err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"ok": true})
}
