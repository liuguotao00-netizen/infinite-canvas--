package handler

import (
	"context"
	"mfncanvas/internal/platform/httpx"
	"net/http"

	"mfncanvas/internal/modules/settings/service"
)

// ActiveBannerAnnouncements 返回当前生效的站点横幅公告。
func (endpoints Endpoints) ActiveBannerAnnouncements(w http.ResponseWriter, r *http.Request) {
	banners, err := endpoints.Service.WithContext(r.Context()).ActiveBannerAnnouncements()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, bannersResponse{Banners: banners})
}

// AdminBannerAnnouncements 管理端分页查询横幅公告。
func (endpoints Endpoints) AdminBannerAnnouncements(w http.ResponseWriter, r *http.Request) {
	if _, ok := endpoints.ActorID(r.Context()); !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := endpoints.Service.WithContext(r.Context()).AdminBannerAnnouncementPage(httpx.ParseQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminCreateBannerAnnouncement 管理端新建横幅公告（记录 actor）。
func (endpoints Endpoints) AdminCreateBannerAnnouncement(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.ActorID(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req service.CreateBannerAnnouncementRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	banner, err := endpoints.Service.WithContext(r.Context()).CreateBannerAnnouncement(actor, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, bannerResponse{Banner: banner})
}

// AdminUpdateBannerAnnouncement 管理端更新横幅公告。
func (endpoints Endpoints) AdminUpdateBannerAnnouncement(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.ActorID(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req service.UpdateBannerAnnouncementRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	banner, err := endpoints.Service.WithContext(r.Context()).UpdateBannerAnnouncement(actor, id, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, bannerResponse{Banner: banner})
}

// AdminDeleteBannerAnnouncement 管理端删除横幅公告。
func (endpoints Endpoints) AdminDeleteBannerAnnouncement(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.ActorID(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := endpoints.Service.WithContext(r.Context()).DeleteBannerAnnouncement(actor, id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, okResponse{OK: true})
}

// Endpoints 横幅公告 handler 的显式依赖。
type Endpoints struct {
	Service service.Service
	ActorID func(context.Context) (string, bool)
}

type okResponse struct {
	OK bool `json:"ok"`
}

type bannersResponse struct {
	Banners any `json:"banners"`
}

type bannerResponse struct {
	Banner any `json:"banner"`
}
