package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/service"
)

const (
	canvasLeaseBodyLimit      = 2048
	canvasOperationsBodyLimit = 32 << 20
)

func ListCanvasProjects(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("page")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("pageSize")))
	result, err := service.CurrentUserCanvasProjectsPage(r.Context(), page, pageSize, r.URL.Query().Get("q"), r.URL.Query().Get("sort"))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func GetCanvasProject(w http.ResponseWriter, r *http.Request, canvasID string) {
	projectJSON, metadata, err := service.CurrentUserCanvasProject(r.Context(), canvasID)
	if err != nil {
		FailError(w, err)
		return
	}
	etag := canvasProjectResponseETag(metadata)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if ifNoneMatch(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	OK(w, map[string]any{"project": json.RawMessage(projectJSON)})
}

func CanvasProjectSyncStatus(w http.ResponseWriter, r *http.Request, canvasID string) {
	status, err := service.CanvasSyncStatus(r.Context(), canvasID)
	if err != nil {
		FailError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	OK(w, status)
}

func ChangeCanvasEditLease(w http.ResponseWriter, r *http.Request, canvasID string) {
	ownerKey, err := service.CanvasOwnerKey(r.Context())
	if err != nil {
		FailError(w, err)
		return
	}
	if !service.AllowCanvasRate("canvas-lease:"+ownerKey, 240, time.Minute) {
		FailWithStatus(w, http.StatusTooManyRequests, "编辑租约请求过于频繁")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, canvasLeaseBodyLimit)
	var req service.CanvasEditLeaseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "租约参数无效")
		return
	}
	result, err := service.ChangeCanvasEditLease(r.Context(), canvasID, req)
	if err != nil {
		FailError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	OK(w, result)
}

func ApplyCanvasOperations(w http.ResponseWriter, r *http.Request, canvasID string) {
	ownerKey, err := service.CanvasOwnerKey(r.Context())
	if err != nil {
		FailError(w, err)
		return
	}
	if !service.AllowCanvasRate("canvas-write:"+ownerKey, 240, time.Minute) {
		FailWithStatus(w, http.StatusTooManyRequests, "画布写入过于频繁")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, canvasOperationsBodyLimit)
	var req service.CanvasOperationsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "画布操作参数无效")
		return
	}
	result, err := service.ApplyCanvasOperations(r.Context(), canvasID, req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func DeleteCanvasProject(w http.ResponseWriter, r *http.Request, canvasID string) {
	if err := service.DeleteCurrentUserCanvasProject(r.Context(), canvasID); err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"id": canvasID})
}

func DeleteUserCanvasProjects(w http.ResponseWriter, r *http.Request) {
	var request struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "画布项目参数无效")
		return
	}
	if err := service.DeleteCurrentUserCanvasProjects(r.Context(), request.IDs); err != nil {
		FailError(w, err)
		return
	}
	OK(w, deletedResponse{Deleted: true})
}

func canvasProjectResponseETag(project model.CanvasProject) string {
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
