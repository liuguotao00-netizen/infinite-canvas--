package handler

import (
	"net/http"
	"strconv"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
)

func (e Endpoints) GetMemory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	view, err := e.Runs.MemoryDocument(r.Context(), user.ID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, view)
}

func (e Endpoints) SaveMemory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	var req agentdto.MemorySaveRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 128<<10); err != nil {
		return
	}
	if req.ExpectedRevision < 1 || req.Entries == nil {
		httpx.FailError(w, kernel.BadRequest("请求参数无效"))
		return
	}
	view, err := e.Runs.SaveMemoryDocument(r.Context(), user.ID, req.ExpectedRevision, *req.Entries)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, view)
}

func (e Endpoints) UpdateMemorySettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	var req agentdto.MemorySettingsRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 4<<10); err != nil {
		return
	}
	view, err := e.Runs.UpdateMemorySettings(r.Context(), user.ID, req.Mode)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, view)
}

func (e Endpoints) MemoryRevisions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))
	revisions, err := e.Runs.MemoryRevisions(r.Context(), user.ID, strings.TrimSpace(r.URL.Query().Get("status")), limit)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if revisions == nil {
		revisions = []agentdto.MemoryRevisionView{}
	}
	httpx.OK(w, agentdto.MemoryRevisionListResponse{Revisions: revisions})
}

func (e Endpoints) UndoMemoryRevision(w http.ResponseWriter, r *http.Request, revisionID string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	view, err := e.Runs.UndoMemoryRevision(r.Context(), user.ID, revisionID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, view)
}

func (e Endpoints) DecideMemoryRevision(w http.ResponseWriter, r *http.Request, revisionID string) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	var req agentdto.MemoryDecisionRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 4<<10); err != nil {
		return
	}
	view, err := e.Runs.DecideMemoryRevision(r.Context(), user.ID, revisionID, req.Decision)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, view)
}

func (e Endpoints) AgentProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	view, err := e.Runs.AgentProfile(r.Context(), user.ID, strings.TrimSpace(r.URL.Query().Get("canvasId")))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, view)
}

func (e Endpoints) UpdateAgentProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	var req agentdto.AgentProfileUpdateRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 64<<10); err != nil {
		return
	}
	view, err := e.Runs.UpdateAgentProfile(r.Context(), user.ID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, view)
}

// AdminMemoryDocuments GET /api/admin/agent/memory-documents：按 page/pageSize/userId 分页查询用户长期记忆。
func (e Endpoints) AdminMemoryDocuments(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	if _, ok := e.requireAdmin(w, r.Context()); !ok {
		return
	}
	adminUser, _ := e.requireUser(r.Context())
	query := r.URL.Query()
	page, _ := strconv.Atoi(strings.TrimSpace(query.Get("page")))
	pageSize, _ := strconv.Atoi(strings.TrimSpace(query.Get("pageSize")))
	resp, err := e.Runs.AdminMemoryDocuments(r.Context(), string(adminUser.Role), strings.TrimSpace(query.Get("userId")), page, pageSize)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if resp.Documents == nil {
		resp.Documents = []agentdto.AdminMemoryDocumentView{}
	}
	httpx.OK(w, resp)
}
