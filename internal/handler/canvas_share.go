package handler

import (
	"encoding/json"
	"net/http"

	"mfncanvas/internal/service"
)

func GetCanvasShare(w http.ResponseWriter, r *http.Request, canvasID string) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	share, err := service.CanvasShareStatusForUser(user.ID, canvasID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"share": share})
}

func CreateCanvasShare(w http.ResponseWriter, r *http.Request, canvasID string) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var req service.CanvasShareRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "分享参数无效")
		return
	}
	share, err := service.CreateCanvasShare(user.ID, canvasID, req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"share": share})
}

func DeleteCanvasShare(w http.ResponseWriter, r *http.Request, canvasID string) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	if err := service.DeleteCanvasShare(user.ID, canvasID); err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"id": canvasID})
}

func PublicCanvasShare(w http.ResponseWriter, r *http.Request, token string) {
	share, err := service.PublicCanvasShareByToken(token)
	if err != nil {
		FailWithStatus(w, http.StatusNotFound, "分享链接无效或已失效")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	OK(w, share)
}

func PublicCanvasShareResource(w http.ResponseWriter, r *http.Request, token, resourceID string) {
	resource, err := service.SharedCanvasResource(token, resourceID)
	if err != nil {
		FailWithStatus(w, http.StatusNotFound, "分享资源不存在")
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	writeResourceFile(w, r, resource, "no-store")
}
