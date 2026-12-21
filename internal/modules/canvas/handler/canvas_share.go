package canvas

import (
	"log/slog"

	canvassvc "mfncanvas/internal/modules/canvas/service"

	// 复用存储子包的资源文件响应实现，统一 Range/下载头策略，避免 handler 反向依赖路由层。
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"

	"net/http"
	"strings"
)

func (endpoints Handler) GetCanvasShare(w http.ResponseWriter, r *http.Request, canvasID string) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	share, err := endpoints.CanvasShareUseCases.CanvasShareStatusForUser(user.ID, canvasID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, canvasShareResponse{Share: share})
}

func (endpoints Handler) CreateCanvasShare(w http.ResponseWriter, r *http.Request, canvasID string) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	if !endpoints.enforceCanvasWriteRateLimit(w, r, strings.TrimSpace(user.ID), "share", canvasShareRateLimit, "分享操作过于频繁") {
		return
	}
	var req canvassvc.CanvasShareRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 8<<10); err != nil {
		return
	}
	share, err := endpoints.CanvasShareUseCases.CreateCanvasShare(user.ID, canvasID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, canvasShareResponse{Share: share})
}

func (endpoints Handler) DeleteCanvasShare(w http.ResponseWriter, r *http.Request, canvasID string) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.Fail(w, "未登录或权限不足")
		return
	}
	if !endpoints.enforceCanvasWriteRateLimit(w, r, strings.TrimSpace(user.ID), "share", canvasShareRateLimit, "分享操作过于频繁") {
		return
	}
	if err := endpoints.CanvasShareUseCases.DeleteCanvasShare(user.ID, canvasID); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, idResponse{ID: canvasID})
}

func (endpoints Handler) PublicCanvasShare(w http.ResponseWriter, r *http.Request, token string) {
	share, err := endpoints.CanvasShareUseCases.PublicCanvasShareByToken(token)
	if err != nil {
		slog.Warn("public canvas share unavailable", "err", err)
		httpx.FailError(w, kernel.NotFound("分享链接无效或已失效"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	httpx.OK(w, share)
}

func (endpoints Handler) PublicCanvasShareResource(w http.ResponseWriter, r *http.Request, token, resourceID string) {
	resource, err := endpoints.CanvasShareUseCases.SharedCanvasResource(token, resourceID)
	if err != nil {
		slog.Warn("public canvas share resource unavailable", "resourceId", resourceID, "err", err)
		httpx.FailError(w, kernel.NotFound("分享资源不存在"))
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	endpoints.WriteResourceFile(w, r, resource, "no-store")
}
