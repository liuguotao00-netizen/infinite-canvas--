package tools

import (
	adminsvc "mfncanvas/internal/modules/admin/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strconv"
)

func (endpoints Endpoints) ListTools(w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	result, err := endpoints.ToolsUseCases.ListCanvasTools(user.ID, adminsvc.ToolListRequest{
		Page: page, PageSize: pageSize, Scope: r.URL.Query().Get("scope"), Type: r.URL.Query().Get("type"), Tag: r.URL.Query().Get("tag"), Search: r.URL.Query().Get("search"),
	})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

func (endpoints Endpoints) ToolDetail(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	toolID, err := strconv.ParseInt(id, 10, 64)
	if err != nil || toolID <= 0 {
		httpx.Fail(w, "工具 ID 无效")
		return
	}
	item, err := endpoints.ToolsUseCases.CanvasToolDetail(user.ID, toolID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, item)
}

func (endpoints Endpoints) SetToolFavorite(w http.ResponseWriter, r *http.Request, id string, favorite bool) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	toolID, err := strconv.ParseInt(id, 10, 64)
	if err != nil || toolID <= 0 {
		httpx.Fail(w, "工具 ID 无效")
		return
	}
	item, err := endpoints.ToolsUseCases.SetCanvasToolFavorite(user.ID, toolID, favorite)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, item)
}
