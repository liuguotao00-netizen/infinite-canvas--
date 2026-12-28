package canvas

import (
	"net/http"
	"strings"

	"mfncanvas/internal/platform/httpx"
)

type restoreCanvasHistoryRequest struct {
	ExpectedRevision int64 `json:"expectedRevision"`
}

type duplicateCanvasProjectRequest struct {
	Title string `json:"title,omitempty"`
}

// ListCanvasHistory 返回当前账号画布的历史快照列表。
func (endpoints Handler) ListCanvasHistory(w http.ResponseWriter, r *http.Request, canvasID string) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	result, err := endpoints.CanvasProjectsUseCases.ListCanvasHistory(r.Context(), strings.TrimSpace(canvasID))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.OK(w, result)
}

// GetCanvasHistorySnapshot 返回指定历史快照详情（含文档正文）。
func (endpoints Handler) GetCanvasHistorySnapshot(w http.ResponseWriter, r *http.Request, canvasID, snapshotID string) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	result, err := endpoints.CanvasProjectsUseCases.GetCanvasHistorySnapshot(r.Context(), strings.TrimSpace(canvasID), strings.TrimSpace(snapshotID))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.OK(w, result)
}

// RestoreCanvasHistory 按 expectedRevision 乐观锁将画布恢复至指定历史快照。
func (endpoints Handler) RestoreCanvasHistory(w http.ResponseWriter, r *http.Request, canvasID, snapshotID string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	var req restoreCanvasHistoryRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	result, err := endpoints.CanvasProjectsUseCases.RestoreCanvasHistory(r.Context(), strings.TrimSpace(canvasID), strings.TrimSpace(snapshotID), req.ExpectedRevision)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.OK(w, result)
}

// DuplicateCanvasProject 在当前账号内复制一张画布项目。
func (endpoints Handler) DuplicateCanvasProject(w http.ResponseWriter, r *http.Request, canvasID string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	var req duplicateCanvasProjectRequest
	if err := httpx.DecodeOptionalJSON(w, r, &req); err != nil {
		return
	}
	result, err := endpoints.CanvasProjectsUseCases.DuplicateCanvasProject(r.Context(), strings.TrimSpace(canvasID), req.Title)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.OK(w, result)
}

// CloneSharedCanvasProject 将公开分享的画布跨账号深克隆到当前登录用户空间。
func (endpoints Handler) CloneSharedCanvasProject(w http.ResponseWriter, r *http.Request, token string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	result, err := endpoints.CanvasShareUseCases.CloneSharedCanvasProject(r.Context(), strings.TrimSpace(token))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.OK(w, result)
}
