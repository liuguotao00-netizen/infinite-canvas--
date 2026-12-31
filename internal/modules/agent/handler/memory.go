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
	view, err := e.Memory.Document(r.Context(), user.ID)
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
	view, err := e.Memory.SaveEntries(r.Context(), user.ID, req.ExpectedRevision, *req.Entries)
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
	view, err := e.Memory.UpdateMode(r.Context(), user.ID, req.Mode)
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
	revisions, err := e.Memory.Revisions(r.Context(), user.ID, strings.TrimSpace(r.URL.Query().Get("status")), limit)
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
	view, err := e.Memory.Undo(r.Context(), user.ID, revisionID)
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
	view, err := e.Memory.Decide(r.Context(), user.ID, revisionID, req.Decision)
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
	view, err := e.Memory.Profile(r.Context(), user.ID, strings.TrimSpace(r.URL.Query().Get("canvasId")))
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
	view, err := e.Memory.UpdateProfile(r.Context(), user.ID, req)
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
	if strings.TrimSpace(string(adminUser.Role)) != "admin" {
		httpx.FailError(w, kernel.Forbidden("权限不足"))
		return
	}
	resp, err := e.Memory.AdminDocuments(r.Context(), strings.TrimSpace(query.Get("userId")), page, pageSize)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if resp.Documents == nil {
		resp.Documents = []agentdto.AdminMemoryDocumentView{}
	}
	httpx.OK(w, resp)
}

// CanvasMemorySettings GET /api/v1/agent/memory/canvas-settings?canvasId=...：读取按画布记忆治理三开关。
func (e Endpoints) CanvasMemorySettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	view, err := e.Memory.CanvasSettings(r.Context(), user.ID, strings.TrimSpace(r.URL.Query().Get("canvasId")))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, view)
}

// UpdateCanvasMemorySettings PATCH /api/v1/agent/memory/canvas-settings：局部更新指定画布记忆治理开关。
func (e Endpoints) UpdateCanvasMemorySettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	var req agentdto.CanvasMemorySettingsPatchRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 8<<10); err != nil {
		return
	}
	view, err := e.Memory.UpdateCanvasSettings(r.Context(), user.ID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, view)
}

// MemoryCandidates GET /api/v1/agent/memory/candidates?canvasId=...：查询指定画布待确认的记忆候选列表。
func (e Endpoints) MemoryCandidates(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	resp, err := e.Memory.ListCandidates(r.Context(), user.ID, strings.TrimSpace(r.URL.Query().Get("canvasId")))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if resp.Candidates == nil {
		resp.Candidates = []agentdto.MemoryCandidateView{}
	}
	httpx.OK(w, resp)
}

// DecideMemoryCandidates POST /api/v1/agent/memory/candidates/decide：批量确认或忽略记忆候选条目。
func (e Endpoints) DecideMemoryCandidates(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	var req agentdto.MemoryCandidateDecideRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 32<<10); err != nil {
		return
	}
	resp, err := e.Memory.DecideCandidates(r.Context(), user.ID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if resp.Candidates == nil {
		resp.Candidates = []agentdto.MemoryCandidateView{}
	}
	httpx.OK(w, resp)
}
