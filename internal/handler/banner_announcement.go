package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/internal/service"
)

func ActiveBannerAnnouncements(w http.ResponseWriter, r *http.Request) {
	banners, err := service.ActiveBannerAnnouncements()
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"banners": banners})
}

func AdminBannerAnnouncements(w http.ResponseWriter, r *http.Request) {
	if _, ok := service.UserFromContext(r.Context()); !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := service.AdminBannerAnnouncementPage(parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminCreateBannerAnnouncement(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req service.CreateBannerAnnouncementRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	banner, err := service.CreateBannerAnnouncement(actor, req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"banner": banner})
}

func AdminUpdateBannerAnnouncement(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req service.UpdateBannerAnnouncementRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	banner, err := service.UpdateBannerAnnouncement(actor, id, req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"banner": banner})
}

func AdminDeleteBannerAnnouncement(w http.ResponseWriter, r *http.Request, id string) {
	if _, ok := service.UserFromContext(r.Context()); !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := service.DeleteBannerAnnouncement(id); err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]bool{"ok": true})
}
