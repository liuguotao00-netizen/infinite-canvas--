// Package handler 是 Agent 公开 API 层：显式 DTO 编解码与 SSE 流编码，无 repository/GORM/业务分支。
package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/modules/agent/application"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/shared/userprincipal"
)

// RunsUseCase 是 Agent Run 生命周期与事件流查询的领域窄接口。
type RunsUseCase interface {
	CreateRun(ctx context.Context, userID string, req agentdto.CreateRunRequest) (*agentdto.CreateRunResponse, error)
	GetRun(ctx context.Context, userID, runID string) (*agentdto.RunSnapshot, error)
	ListRuns(ctx context.Context, userID, projectID, conversationID string) ([]agentdto.RunSnapshot, error)
	CancelRun(ctx context.Context, userID, runID string) (*agentdto.RunSnapshot, error)
	DeleteConversation(ctx context.Context, userID, projectID, conversationID string) (int64, error)
	ListEventsAfter(ctx context.Context, runID string, afterSeq int64, limit int) ([]agentdto.RunEvent, bool, error)
	Broker() *application.EventBroker
}

// ActionsUseCase 是审批卡查询、决策与重报价的领域窄接口。
type ActionsUseCase interface {
	ListActions(ctx context.Context, user, project, conversation string) ([]agentdto.ActionCard, error)
	DecideAction(ctx context.Context, user string, d agentdto.ActionDecision) (agentdto.ActionCard, error)
	ReviseAction(ctx context.Context, userID string, req agentdto.ActionEditRequest) (agentdto.ActionCard, error)
}

// WorkUseCase 是会话协作表单、等待恢复、权限与外部平台调用的领域窄接口。
type WorkUseCase interface {
	ConversationWork(ctx context.Context, user string, d agentdto.WorkRequest, op string) (agentdto.WorkSnapshot, error)
	ResumeWorkWaiting(ctx context.Context, user string, req agentdto.WorkResumeRequest) (agentdto.WorkSnapshot, error)
	SessionAccess(ctx context.Context, user string, p agentdto.SessionPermission, save bool) (agentdto.SessionPermission, error)
	StagePlatformCall(ctx context.Context, user string, d agentdto.PlatformCall) (agentdto.ActionCard, error)
	QueryPlatformTool(ctx context.Context, user string, d agentdto.PlatformQuery) (map[string]any, error)
}

// UndoUseCase 是单步画布 CAS 撤销的领域窄接口。
type UndoUseCase interface {
	UndoCanvasStep(ctx context.Context, userID, runID string, req agentdto.UndoCanvasStepRequest) (agentdto.UndoCanvasStepResponse, error)
}

// AdminPolicyUseCase 是管理端工具策略读写的领域窄接口。
type AdminPolicyUseCase interface {
	AdminToolPolicy(ctx context.Context) (agentdto.AdminToolPolicyView, error)
	UpdateAdminToolPolicy(ctx context.Context, actorID string, expectedRevision int64, disabledTools []string) (agentdto.AdminToolPolicyView, error)
}

// MemoryUseCase 是 handler/memory.go 消费长期记忆与偏好用例的领域窄接口（直接由 memory.Service 满足，零转发、零子包穿透）。
type MemoryUseCase interface {
	Document(ctx context.Context, userID string) (agentdto.MemoryDocumentView, error)
	SaveEntries(ctx context.Context, userID string, expectedRevision int64, entries []agentdto.MemoryEntryInput) (agentdto.MemoryDocumentView, error)
	UpdateMode(ctx context.Context, userID, mode string) (agentdto.MemoryDocumentView, error)
	Revisions(ctx context.Context, userID, status string, limit int) ([]agentdto.MemoryRevisionView, error)
	Undo(ctx context.Context, userID, revisionID string) (agentdto.MemoryDocumentView, error)
	Decide(ctx context.Context, userID, revisionID, decision string) (agentdto.MemoryDocumentView, error)
	Profile(ctx context.Context, userID, canvasID string) (agentdto.AgentProfileView, error)
	UpdateProfile(ctx context.Context, userID string, input agentdto.AgentProfileUpdateRequest) (agentdto.AgentProfileView, error)
	CanvasSettings(ctx context.Context, userID, canvasID string) (agentdto.CanvasMemorySettingsView, error)
	UpdateCanvasSettings(ctx context.Context, userID string, req agentdto.CanvasMemorySettingsPatchRequest) (agentdto.CanvasMemorySettingsView, error)
	ListCandidates(ctx context.Context, userID, canvasID string) (agentdto.MemoryCandidateListResponse, error)
	DecideCandidates(ctx context.Context, userID string, req agentdto.MemoryCandidateDecideRequest) (agentdto.MemoryCandidateDecideResponse, error)
	AdminDocuments(ctx context.Context, userID string, page, pageSize int) (agentdto.AdminMemoryDocumentListResponse, error)
}

type Endpoints struct {
	Runs            RunsUseCase
	Actions         ActionsUseCase
	Works           WorkUseCase
	Undo            UndoUseCase
	AdminPolicy     AdminPolicyUseCase
	Memory          MemoryUseCase
	UserFromContext func(ctx context.Context) (userprincipal.AuthUser, bool)
	RequireWritable func(userID string) error
	Metrics         *observability.Metrics
	ShutdownCh      <-chan struct{}
}

func (e Endpoints) requireUser(ctx context.Context) (userprincipal.AuthUser, bool) {
	if e.UserFromContext == nil {
		return userprincipal.AuthUser{}, false
	}
	user, ok := e.UserFromContext(ctx)
	return user, ok && user.ID != ""
}

func (e Endpoints) Work(w http.ResponseWriter, r *http.Request) {
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("请登录"))
		return
	}
	q := r.URL.Query()
	d := agentdto.WorkRequest{Project: q.Get("projectId"), Conversation: q.Get("conversationId")}
	op := "read"
	if r.Method == http.MethodPost {
		if err := httpx.DecodeJSONWithLimit(w, r, &d, 65536); err != nil {
			return
		}
		op = "propose"
		if strings.HasSuffix(r.URL.Path, "/answer") {
			op = "answer"
		}
		if strings.HasSuffix(r.URL.Path, "/advice") {
			op = "acknowledge"
		}
		if d.Runtime != "" && d.Runtime != "external" {
			httpx.FailError(w, kernel.BadRequest("运行时不支持从表单接口登记"))
			return
		}
	}
	out, err := e.Works.ConversationWork(r.Context(), user.ID, d, op)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	// 只有 GET 轮询读取走 ETag 条件请求；POST 写入保持普通信封，保证提交后立即拿到最新快照。
	if r.Method == http.MethodGet {
		httpx.OKConditional(w, r, out)
		return
	}
	httpx.OK(w, out)
}

// WorkResume POST /api/v1/agent/work/resume：Codex 等待调用恢复权的 claim/complete/release。
func (e Endpoints) WorkResume(w http.ResponseWriter, r *http.Request) {
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("请登录"))
		return
	}
	var d agentdto.WorkResumeRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &d, 16384); err != nil {
		return
	}
	out, err := e.Works.ResumeWorkWaiting(r.Context(), user.ID, d)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, out)
}
func (e Endpoints) SessionAccess(w http.ResponseWriter, r *http.Request) {
	u, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("请登录"))
		return
	}
	q := r.URL.Query()
	p := agentdto.SessionPermission{ProjectID: q.Get("projectId"), ConversationID: q.Get("conversationId")}
	save := r.Method == http.MethodPut
	if save {
		if err := httpx.DecodeJSONWithLimit(w, r, &p, 16384); err != nil {
			return
		}
	}
	out, e2 := e.Works.SessionAccess(r.Context(), u.ID, p, save)
	if e2 != nil {
		httpx.FailError(w, e2)
		return
	}
	httpx.OK(w, out)
}
func (e Endpoints) PlatformCall(w http.ResponseWriter, r *http.Request) {
	u, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("请登录"))
		return
	}
	var d agentdto.PlatformCall
	if err := httpx.DecodeJSONWithLimit(w, r, &d, 1<<20); err != nil {
		return
	}
	card, err := e.Works.StagePlatformCall(r.Context(), u.ID, d)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, card)
}
func (e Endpoints) PlatformQuery(w http.ResponseWriter, r *http.Request) {
	u, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("请登录"))
		return
	}
	var d agentdto.PlatformQuery
	if err := httpx.DecodeJSONWithLimit(w, r, &d, 1<<20); err != nil {
		return
	}
	out, err := e.Works.QueryPlatformTool(r.Context(), u.ID, d)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, out)
}

func (e Endpoints) ListActions(w http.ResponseWriter, r *http.Request) {
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("请登录"))
		return
	}
	q := r.URL.Query()
	out, err := e.Actions.ListActions(r.Context(), user.ID, q.Get("projectId"), q.Get("conversationId"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	// 前端周期性读取该列表；内容未变化时走 ETag 条件请求返回空体 304。
	httpx.OKConditional(w, r, out)
}

// DecideAction 处理 Agent 审批决策。
// 存储只读态下放行拒绝/取消/观察等非写入决策，仅对产生新写入的 approved 决策执行只读校验；
// 旧 decision="undo" 双轨已硬切移除，传入时由用例层直接返回 400 invalid_argument。
func (e Endpoints) DecideAction(w http.ResponseWriter, r *http.Request) {
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("请登录"))
		return
	}
	var d agentdto.ActionDecision
	if err := httpx.DecodeJSONWithLimit(w, r, &d, 16384); err != nil {
		return
	}
	decision := strings.ToLower(strings.TrimSpace(d.Decision))
	if (decision == "approved" || decision == "approve") && e.RequireWritable != nil {
		if err := e.RequireWritable(user.ID); err != nil {
			httpx.FailError(w, err)
			return
		}
	}
	out, err := e.Actions.DecideAction(r.Context(), user.ID, d)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, out)
}

func (e Endpoints) ReviseAction(w http.ResponseWriter, r *http.Request) {
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("请登录"))
		return
	}
	var d agentdto.ActionEditRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &d, 1<<20); err != nil {
		return
	}
	out, err := e.Actions.ReviseAction(r.Context(), user.ID, d)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, out)
}

// CreateRun POST /api/v1/agent/runs
func (e Endpoints) CreateRun(w http.ResponseWriter, r *http.Request) {
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	var req agentdto.CreateRunRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 2<<20); err != nil {
		return
	}
	resp, err := e.Runs.CreateRun(r.Context(), user.ID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, resp)
}

// GetRun GET /api/v1/agent/runs/:id
func (e Endpoints) GetRun(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	snapshot, err := e.Runs.GetRun(r.Context(), user.ID, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, snapshot)
}

// ListRuns GET /api/v1/agent/runs?conversationId=&projectId=
func (e Endpoints) ListRuns(w http.ResponseWriter, r *http.Request) {
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	query := r.URL.Query()
	runs, err := e.Runs.ListRuns(r.Context(), user.ID, strings.TrimSpace(query.Get("projectId")), strings.TrimSpace(query.Get("conversationId")))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, agentdto.ListRunsResponse{Runs: runs})
}

// CancelRun POST /api/v1/agent/runs/:id/cancel
func (e Endpoints) CancelRun(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	snapshot, err := e.Runs.CancelRun(r.Context(), user.ID, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, agentdto.CancelRunResponse{Run: *snapshot})
}

// UndoCanvasStep POST /api/v1/agent/runs/:id/undo：按双哈希 CAS 精准撤销该 Run 最新一步画布变更。
func (e Endpoints) UndoCanvasStep(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	var req agentdto.UndoCanvasStepRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 16384); err != nil {
		return
	}
	resp, err := e.Undo.UndoCanvasStep(r.Context(), user.ID, id, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, resp)
}

// AdminListTools GET /api/admin/agent/tools
func (e Endpoints) AdminListTools(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	if _, ok := e.requireAdmin(w, r.Context()); !ok {
		return
	}
	view, err := e.AdminPolicy.AdminToolPolicy(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.OK(w, view)
}

// AdminSaveToolPolicy PUT /api/admin/agent/tools
func (e Endpoints) AdminSaveToolPolicy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		httpx.FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := e.requireAdmin(w, r.Context())
	if !ok {
		return
	}
	var req struct {
		ExpectedRevision *int64    `json:"expectedRevision"`
		DisabledTools    *[]string `json:"disabledTools"`
	}
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 16<<10); err != nil {
		return
	}
	if req.ExpectedRevision == nil || *req.ExpectedRevision < 1 || req.DisabledTools == nil {
		httpx.FailError(w, kernel.BadRequest("请求参数无效"))
		return
	}
	view, err := e.AdminPolicy.UpdateAdminToolPolicy(r.Context(), user.ID, *req.ExpectedRevision, *req.DisabledTools)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.OK(w, view)
}

func (e Endpoints) requireAdmin(w http.ResponseWriter, ctx context.Context) (userprincipal.AuthUser, bool) {
	user, ok := e.requireUser(ctx)
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return userprincipal.AuthUser{}, false
	}
	if string(user.Role) != "admin" {
		httpx.FailError(w, kernel.Forbidden("权限不足"))
		return userprincipal.AuthUser{}, false
	}
	return user, true
}

// DeleteConversation DELETE /api/v1/agent/conversations/:id?projectId=...
// 校验账号与项目归属，先落墓碑并取消该会话活跃 Run，再物理清理会话持久化数据并永久保留 deleted 墓碑禁止复用；
// 幂等，不跨用户/画布/会话；存在未决收费尝试时返回 409 且不取消 Run、不删数据。
func (e Endpoints) DeleteConversation(w http.ResponseWriter, r *http.Request, conversationID string) {
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	id := strings.TrimSpace(conversationID)
	if id == "" {
		httpx.FailError(w, kernel.BadRequest("conversationId 不能为空"))
		return
	}
	projectID := strings.TrimSpace(r.URL.Query().Get("projectId"))
	if projectID == "" {
		httpx.FailError(w, kernel.BadRequest("projectId 不能为空"))
		return
	}
	deleted, err := e.Runs.DeleteConversation(r.Context(), user.ID, projectID, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, agentdto.DeleteConversationResponse{ProjectID: projectID, ConversationID: id, DeletedRuns: deleted})
}

// StreamEvents GET /api/v1/agent/runs/:id/events?after=<seq>
//   - event: agent_event 携带 id=seq（PG 检查点事件）；
//   - event: agent_delta 无 id、不动 cursor、不查 PG（纯内存/PubSub 临时流式增量）；
//   - event: run_snapshot 不推进游标；15s heartbeat 直接续等不查库；终态关闭。
func (e Endpoints) StreamEvents(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := e.requireUser(r.Context())
	if !ok {
		httpx.FailError(w, kernel.Unauthorized("未登录或权限不足"))
		return
	}
	initialSnapshot, err := e.Runs.GetRun(r.Context(), user.ID, id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	cursor := int64(0)
	if raw := strings.TrimSpace(r.URL.Query().Get("after")); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed >= 0 {
			cursor = parsed
		}
	} else if raw := strings.TrimSpace(r.Header.Get("Last-Event-ID")); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed >= 0 {
			cursor = parsed
		}
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		httpx.FailError(w, kernel.NewAppError(500, "当前连接不支持流式响应"))
		return
	}
	headers := w.Header()
	headers.Set("Content-Type", "text/event-stream; charset=utf-8")
	headers.Set("Cache-Control", "no-cache, no-transform")
	headers.Set("Connection", "keep-alive")
	headers.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if e.Metrics != nil && e.Metrics.AgentSSEConnections != nil {
		e.Metrics.AgentSSEConnections.Inc()
		defer e.Metrics.AgentSSEConnections.Dec()
	}

	notify, unsubscribe := e.Runs.Broker().Subscribe(id)
	defer unsubscribe()
	deltaCh, unsubscribeDelta := e.Runs.Broker().SubscribeDelta(id)
	defer unsubscribeDelta()
	ticker := time.NewTicker(e.Runs.Broker().PollInterval())
	defer ticker.Stop()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	writeSnapshotValue := func(snapshot *agentdto.RunSnapshot) error {
		raw, marshalErr := json.Marshal(snapshot)
		if marshalErr != nil {
			return marshalErr
		}
		_, writeErr := fmt.Fprintf(w, "event: run_snapshot\ndata: %s\n\n", raw)
		return writeErr
	}
	writeDelta := func(delta agentdto.EphemeralDelta) error {
		raw, marshalErr := json.Marshal(delta)
		if marshalErr != nil {
			return nil
		}
		if _, writeErr := fmt.Fprintf(w, "event: agent_delta\ndata: %s\n\n", raw); writeErr != nil {
			return writeErr
		}
		flusher.Flush()
		return nil
	}
	drainReadyDeltas := func() error {
		// 优先排空已到达缓冲的临时增量帧（有界 64 帧防饥饿），确保客户端先见 delta 再见权威 message_end。
		for range 64 {
			select {
			case delta := <-deltaCh:
				if err := writeDelta(delta); err != nil {
					return err
				}
			default:
				return nil
			}
		}
		return nil
	}
	isTerminalStatus := func(status string) bool {
		return status == agentdto.RunStatusCompleted || status == agentdto.RunStatusFailed || status == agentdto.RunStatusCancelled
	}

	if err := writeSnapshotValue(initialSnapshot); err != nil {
		return
	}
	flusher.Flush()

	needCheckEvents := true
	checkTerminal := true
	for {
		if needCheckEvents {
			if err := drainReadyDeltas(); err != nil {
				return
			}
			events, hasMore, err := e.Runs.ListEventsAfter(r.Context(), id, cursor, 500)
			if err != nil {
				return
			}
			for _, event := range events {
				raw, marshalErr := json.Marshal(event)
				if marshalErr != nil {
					continue
				}
				if _, writeErr := fmt.Fprintf(w, "id: %d\nevent: agent_event\ndata: %s\n\n", event.Sequence, raw); writeErr != nil {
					return
				}
				cursor = event.Sequence
			}
			if len(events) > 0 {
				flusher.Flush()
				checkTerminal = true
			}
			if hasMore {
				continue
			}
			if checkTerminal {
				snapshot, err := e.Runs.GetRun(r.Context(), user.ID, id)
				if err != nil {
					return
				}
				if snapshot.LatestEventSeq <= cursor && isTerminalStatus(snapshot.Status) {
					if err := writeSnapshotValue(snapshot); err != nil {
						return
					}
					flusher.Flush()
					return
				}
			}
			needCheckEvents = false
			checkTerminal = false
		}

		select {
		case <-r.Context().Done():
			return
		case <-e.ShutdownCh:
			return
		case delta := <-deltaCh:
			if err := writeDelta(delta); err != nil {
				return
			}
		case <-notify:
			needCheckEvents = true
		case <-ticker.C:
			needCheckEvents = true
			checkTerminal = true
		case <-heartbeat.C:
			if _, writeErr := fmt.Fprintf(w, ": heartbeat\n\n"); writeErr != nil {
				return
			}
			flusher.Flush()
			continue
		}
	}
}
