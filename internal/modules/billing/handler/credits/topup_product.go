package billing

import (
	billingsvc "mfncanvas/internal/modules/billing/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strings"
)

func (endpoints Endpoints) PublicTopupProducts(w http.ResponseWriter, r *http.Request) {
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	items, err := endpoints.TopupProductUseCases.ListPublicTopupProducts(kind)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, items)
}

func (endpoints Endpoints) AdminTopupProducts(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	items, err := endpoints.TopupProductUseCases.AdminListTopupProducts(actor.Actor(), kind)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, items)
}

func (endpoints Endpoints) AdminSaveTopupProduct(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req billingsvc.TopupProductRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	item, err := endpoints.TopupProductUseCases.AdminSaveTopupProduct(actor.Actor(), req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, item)
}

func (endpoints Endpoints) AdminDeleteTopupProduct(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := endpoints.TopupProductUseCases.AdminDeleteTopupProduct(actor.Actor(), id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, okResponse{OK: true})
}
