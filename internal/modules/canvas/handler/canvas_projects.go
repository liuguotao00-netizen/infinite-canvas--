package canvas

import (
	"encoding/json"
	"fmt"
	canvasdto "mfncanvas/internal/modules/canvas/dto"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strconv"
	"strings"
)

const (
	canvasLeaseBodyLimit      = 2048
	canvasOperationsBodyLimit = 32 << 20
)

// ListCanvasProjects 分页查询当前用户的画布库。
func (endpoints Handler) ListCanvasProjects(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("page")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("pageSize")))
	result, err := endpoints.CanvasProjectsUseCases.CurrentUserCanvasProjectsPage(r.Context(), page, pageSize, r.URL.Query().Get("q"), r.URL.Query().Get("sort"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// GetCanvasProject 读取单个画布并输出 ETag/条件请求支持。
func (endpoints Handler) GetCanvasProject(w http.ResponseWriter, r *http.Request, canvasID string) {
	projectJSON, metadata, err := endpoints.CanvasProjectsUseCases.CurrentUserCanvasProject(r.Context(), canvasID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	etag := canvasProjectResponseETag(metadata)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if ifNoneMatch(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	httpx.OK(w, canvasProjectResponse{Project: json.RawMessage(projectJSON)})
}

// CanvasProjectSyncStatus 返回当前 revision 与有效编辑租约。
func (endpoints Handler) CanvasProjectSyncStatus(w http.ResponseWriter, r *http.Request, canvasID string) {
	status, err := endpoints.CanvasProjectsUseCases.CanvasSyncStatus(r.Context(), canvasID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.OK(w, status)
}

// ChangeCanvasEditLease 获取/续期/释放节点级编辑租约（2 KiB 小请求体上限）。
func (endpoints Handler) ChangeCanvasEditLease(w http.ResponseWriter, r *http.Request, canvasID string) {
	ownerKey, err := endpoints.CanvasProjectsUseCases.CanvasOwnerKey(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if !endpoints.enforceCanvasWriteRateLimit(w, r, ownerKey, "lease", canvasLeaseRateLimit, "编辑租约请求过于频繁") {
		return
	}
	var req canvassvc.CanvasEditLeaseRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, canvasLeaseBodyLimit); err != nil {
		return
	}
	result, err := endpoints.CanvasProjectsUseCases.ChangeCanvasEditLease(r.Context(), canvasID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.OK(w, result)
}

// ApplyCanvasOperations 应用整批画布操作（批量写入保留 32 MiB 显式上限）。
func (endpoints Handler) ApplyCanvasOperations(w http.ResponseWriter, r *http.Request, canvasID string) {
	ownerKey, err := endpoints.CanvasProjectsUseCases.CanvasOwnerKey(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if !endpoints.enforceCanvasWriteRateLimit(w, r, ownerKey, "write", canvasWriteRateLimit, "画布写入过于频繁") {
		return
	}
	var req canvassvc.CanvasOperationsRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, canvasOperationsBodyLimit); err != nil {
		return
	}
	result, err := endpoints.CanvasProjectsUseCases.ApplyCanvasOperations(r.Context(), canvasID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// RenameCanvasProject 修改画布标题，返回最新画布投影。
func (endpoints Handler) RenameCanvasProject(w http.ResponseWriter, r *http.Request, canvasID string) {
	ownerKey, err := endpoints.CanvasProjectsUseCases.CanvasOwnerKey(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if !endpoints.enforceCanvasWriteRateLimit(w, r, ownerKey, "rename", canvasRenameRateLimit, "重命名请求过于频繁") {
		return
	}
	var request struct {
		Title string `json:"title"`
	}
	if err := httpx.DecodeJSONWithLimit(w, r, &request, 4<<10); err != nil {
		return
	}
	payload, err := endpoints.CanvasProjectsUseCases.RenameCanvasProject(r.Context(), canvasID, request.Title)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, canvasProjectResponse{Project: payload})
}

// DeleteCanvasProject 删除单个画布。
func (endpoints Handler) DeleteCanvasProject(w http.ResponseWriter, r *http.Request, canvasID string) {
	ownerKey, err := endpoints.CanvasProjectsUseCases.CanvasOwnerKey(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if !endpoints.enforceCanvasWriteRateLimit(w, r, ownerKey, "delete", canvasDeleteRateLimit, "删除请求过于频繁") {
		return
	}
	if err := endpoints.CanvasProjectsUseCases.DeleteCurrentUserCanvasProject(r.Context(), canvasID); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, idResponse{ID: canvasID})
}

// DeleteUserCanvasProjects 批量删除当前用户的画布。
func (endpoints Handler) DeleteUserCanvasProjects(w http.ResponseWriter, r *http.Request) {
	ownerKey, err := endpoints.CanvasProjectsUseCases.CanvasOwnerKey(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if !endpoints.enforceCanvasWriteRateLimit(w, r, ownerKey, "delete", canvasDeleteRateLimit, "删除请求过于频繁") {
		return
	}
	var request struct {
		IDs []string `json:"ids"`
	}
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	if err := endpoints.CanvasProjectsUseCases.DeleteCurrentUserCanvasProjects(r.Context(), request.IDs); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, deletedResponse{Deleted: true})
}

func canvasProjectResponseETag(project canvasdto.CanvasProject) string {
	revision := project.Revision
	if revision < 1 {
		revision = 1
	}
	return `W/` + strconv.Quote(fmt.Sprintf("canvas-%d", revision))
}

func ifNoneMatch(header string, etag string) bool {
	normalize := func(value string) string {
		value = strings.TrimSpace(value)
		if len(value) >= 2 && strings.EqualFold(value[:2], "W/") {
			return strings.TrimSpace(value[2:])
		}
		return value
	}
	etag = normalize(etag)
	for _, candidate := range strings.Split(header, ",") {
		candidate = normalize(candidate)
		if candidate == "*" || candidate == etag {
			return true
		}
	}
	return false
}
