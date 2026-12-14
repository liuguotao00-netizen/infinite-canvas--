package handler

import (
	"net/http"
	"strconv"

	"mfncanvas/internal/service"
)

func ListTools(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	result, err := service.ListCanvasTools(user.ID, service.ToolListRequest{
		Page: page, PageSize: pageSize, Scope: r.URL.Query().Get("scope"), Type: r.URL.Query().Get("type"), Tag: r.URL.Query().Get("tag"), Search: r.URL.Query().Get("search"),
	})
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func ToolDetail(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	toolID, err := strconv.ParseInt(id, 10, 64)
	if err != nil || toolID <= 0 {
		Fail(w, "工具 ID 无效")
		return
	}
	item, err := service.CanvasToolDetail(user.ID, toolID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, item)
}

func SetToolFavorite(w http.ResponseWriter, r *http.Request, id string, favorite bool) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	toolID, err := strconv.ParseInt(id, 10, 64)
	if err != nil || toolID <= 0 {
		Fail(w, "工具 ID 无效")
		return
	}
	item, err := service.SetCanvasToolFavorite(user.ID, toolID, favorite)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, item)
}
