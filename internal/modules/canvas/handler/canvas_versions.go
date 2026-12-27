package canvas

import (
	canvassvc "mfncanvas/internal/modules/canvas/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strconv"
	"strings"
)

const canvasVersionBodyLimit = 2 << 20

// ListCanvasVersions 分页读取当前账号画布的媒体版本历史（按版本号倒序）。
func (endpoints Handler) ListCanvasVersions(w http.ResponseWriter, r *http.Request, canvasID string) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	query := r.URL.Query()
	page, _ := strconv.Atoi(strings.TrimSpace(query.Get("page")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(query.Get("pageSize")))
	result, err := endpoints.CanvasVersionUseCases.ListCanvasMediaVersions(r.Context(), canvasID, strings.TrimSpace(query.Get("nodeId")), page, pageSize)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.OK(w, result)
}

// CreateCanvasVersion 登记不可变媒体版本或分支（同去重键幂等返回原版本）。
func (endpoints Handler) CreateCanvasVersion(w http.ResponseWriter, r *http.Request, canvasID string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	ownerKey, err := endpoints.CanvasVersionUseCases.CanvasOwnerKey(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if !endpoints.enforceCanvasWriteRateLimit(w, r, ownerKey, "version", canvasVersionRateLimit, "版本登记请求过于频繁") {
		return
	}
	var req canvassvc.CanvasMediaVersionCreateRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, canvasVersionBodyLimit); err != nil {
		return
	}
	result, err := endpoints.CanvasVersionUseCases.CreateCanvasMediaVersion(r.Context(), canvasID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.OK(w, result)
}

// DeleteCanvasVersion 删除非当前且无子分支的历史版本；不回收资源文件。
func (endpoints Handler) DeleteCanvasVersion(w http.ResponseWriter, r *http.Request, canvasID, versionID string) {
	if r.Method != http.MethodDelete {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	ownerKey, err := endpoints.CanvasVersionUseCases.CanvasOwnerKey(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if !endpoints.enforceCanvasWriteRateLimit(w, r, ownerKey, "version", canvasVersionRateLimit, "版本删除请求过于频繁") {
		return
	}
	if err := endpoints.CanvasVersionUseCases.DeleteCanvasMediaVersion(r.Context(), canvasID, versionID); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, deletedResponse{Deleted: true})
}
