package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"mfncanvas/internal/modules/agent/application"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/shared/userprincipal"
)

type handlerFakeCanvas struct{}

func (handlerFakeCanvas) GetProject(_ context.Context, _, _ string) (agentdto.CanvasProjectSnapshot, error) {
	return agentdto.CanvasProjectSnapshot{ID: "p1", Title: "画布", Revision: 1, Nodes: []map[string]any{}, Connections: []map[string]any{}, Raw: map[string]any{}}, nil
}
func (handlerFakeCanvas) ApplyOperations(_ context.Context, _, _, mutationID string, _ int64, _ []map[string]any) (agentdto.CanvasApplyResult, error) {
	return agentdto.CanvasApplyResult{Revision: 2, MutationID: mutationID}, nil
}
func (handlerFakeCanvas) ApplyOperationsWithSnapshot(_ context.Context, _, _, mutationID string, _ int64, _ []map[string]any) (agentdto.CanvasSemanticSnapshotResult, error) {
	return agentdto.CanvasSemanticSnapshotResult{Revision: 2, MutationID: mutationID}, nil
}
func (handlerFakeCanvas) UndoSemanticSnapshot(_ context.Context, _, _, _, beforeHash, _ string, _ func(unit any) error) (agentdto.CanvasSemanticUndoResult, error) {
	return agentdto.CanvasSemanticUndoResult{Revision: 3, CurrentSnapshotHash: beforeHash}, nil
}
func (handlerFakeCanvas) RenameProject(_ context.Context, _, _, _ string) error { return nil }

type handlerFakeCatalog struct{}

func (handlerFakeCatalog) ResolveTextModel(_ context.Context, _ string, selection agentdto.ModelSelection, _ []string) (agentdto.ResolvedModelInfo, error) {
	return agentdto.ResolvedModelInfo{
		RouteID: "r1", LogicalModelID: selection.LogicalModelID, ChannelID: "ch-1", ModelKey: "m1",
		Config: map[string]any{"channelId": "ch-1", "model": "m1"}, ThinkingLevels: []string{"off", "high"}, ThinkingDefault: "off", SupportsThinking: true,
		SupportsNativeTools: true,
	}, nil
}
func (handlerFakeCatalog) ListTextModels(_ context.Context, _ string) ([]agentdto.ResolvedModelInfo, error) {
	return nil, nil
}
func (handlerFakeCatalog) ListMediaModels(_ context.Context, _, _, _, _ string, _ []string) ([]map[string]any, error) {
	return nil, nil
}
func (handlerFakeCatalog) PreflightMedia(_ context.Context, _ string, _ map[string]any) (map[string]any, error) {
	return map[string]any{"ok": true}, nil
}
func (handlerFakeCatalog) GenerationConfig(_ context.Context, _ string, _ agentdto.ModelSelection) (map[string]any, error) {
	return map[string]any{}, nil
}

func newHandlerTestService(t *testing.T) (*application.Service, Endpoints) {
	t.Helper()
	db := testdb.OpenTestDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := application.NewService(db, application.Ports{
		Workspace: application.WorkspacePorts{Canvas: handlerFakeCanvas{}},
		Media:     application.MediaPorts{Catalog: handlerFakeCatalog{}},
	}, application.Config{InstanceID: "handler-test"}, logger, nil)
	t.Cleanup(func() { svc.Close(time.Second) })
	endpoints := Endpoints{
		Runs:        svc,
		Actions:     svc,
		Works:       svc,
		Undo:        svc,
		AdminPolicy: svc,
		Memory:      svc.Memory(),
		UserFromContext: func(context.Context) (userprincipal.AuthUser, bool) {
			return userprincipal.AuthUser{ID: "u1"}, true
		},
	}
	return svc, endpoints
}

func TestDeleteConversationHandlerAuthOwnershipAndIdempotency(t *testing.T) {
	svc, endpoints := newHandlerTestService(t)
	ctx := context.Background()
	created, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ConversationID: "conv-del", ProjectID: "p1", Prompt: "待删除", IdempotencyKey: "idem-handler-delete",
		ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 未登录 401。
	unauthorized := endpoints
	unauthorized.UserFromContext = nil
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/agent/conversations/conv-del?projectId=p1", nil)
	unauthorized.DeleteConversation(rec, req, "conv-del")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized delete status = %d body=%s", rec.Code, rec.Body.String())
	}
	// 空会话 ID 400。
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/agent/conversations/?projectId=p1", nil)
	endpoints.DeleteConversation(rec, req, "  ")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty conversation id status = %d body=%s", rec.Code, rec.Body.String())
	}
	// 缺少 projectId 400（不能按会话 ID 跨画布清理）。
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/agent/conversations/conv-del", nil)
	endpoints.DeleteConversation(rec, req, "conv-del")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "projectId") {
		t.Fatalf("missing projectId status = %d body=%s", rec.Code, rec.Body.String())
	}

	// 其他用户删除同名会话：成功但清理 0 条，不影响 u1 数据。
	other := endpoints
	other.UserFromContext = func(context.Context) (userprincipal.AuthUser, bool) {
		return userprincipal.AuthUser{ID: "u2"}, true
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/agent/conversations/conv-del?projectId=p1", nil)
	other.DeleteConversation(rec, req, "conv-del")
	if rec.Code != http.StatusOK {
		t.Fatalf("other user delete status = %d body=%s", rec.Code, rec.Body.String())
	}
	var otherEnvelope struct {
		Code int `json:"code"`
		Data struct {
			ProjectID      string `json:"projectId"`
			ConversationID string `json:"conversationId"`
			DeletedRuns    int64  `json:"deletedRuns"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &otherEnvelope); err != nil || otherEnvelope.Code != 0 || otherEnvelope.Data.DeletedRuns != 0 || otherEnvelope.Data.ProjectID != "p1" {
		t.Fatalf("unexpected other user delete response: err=%v body=%s", err, rec.Body.String())
	}
	if _, err := svc.GetRun(ctx, "u1", created.Run.ID); err != nil {
		t.Fatalf("other user must not delete u1 run: %v", err)
	}

	// u1 删除（不再需要 sessionVersion）：清理该会话数据并落永久墓碑；重复调用幂等返回 0。
	deleteAsU1 := func() (int, int64, string) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/agent/conversations/conv-del?projectId=p1", nil)
		endpoints.DeleteConversation(rec, req, "conv-del")
		var envelope struct {
			Code int `json:"code"`
			Data struct {
				ProjectID      string `json:"projectId"`
				ConversationID string `json:"conversationId"`
				DeletedRuns    int64  `json:"deletedRuns"`
			} `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &envelope)
		return rec.Code, envelope.Data.DeletedRuns, rec.Body.String()
	}
	status, deleted, body := deleteAsU1()
	if status != http.StatusOK || deleted != 1 {
		t.Fatalf("u1 delete expected 200/1, got %d/%d body=%s", status, deleted, body)
	}
	if _, err := svc.GetRun(ctx, "u1", created.Run.ID); err == nil {
		t.Fatal("run should be removed after delete")
	}
	status, deleted, body = deleteAsU1()
	if status != http.StatusOK || deleted != 0 {
		t.Fatalf("repeat delete expected 200/0, got %d/%d body=%s", status, deleted, body)
	}
	// 已删除的 conversation_id 永久禁止复用建 Run（409）。
	rec = httptest.NewRecorder()
	reuseBody := `{"conversationId":"conv-del","projectId":"p1","prompt":"复用旧会话","idempotencyKey":"idem-reuse-rejected","maxCredits":200,"modelSelection":{"logicalModelId":"logical-1"}}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/agent/runs", strings.NewReader(reuseBody))
	endpoints.CreateRun(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("deleted conversation reuse must return 409, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestSSEEventsReplayCursorAndTerminalClose(t *testing.T) {
	svc, endpoints := newHandlerTestService(t)
	created, err := svc.CreateRun(context.Background(), "u1", agentdto.CreateRunRequest{
		ConversationID: "c1", ProjectID: "p1", Prompt: "hi", IdempotencyKey: "idem-sse",
		ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	// 等待后台执行失败收敛到终态（未配置 Processes/Bridge）。
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snapshot, err := svc.GetRun(context.Background(), "u1", created.Run.ID)
		if err == nil && (snapshot.Status == agentdto.RunStatusFailed || snapshot.Status == agentdto.RunStatusCompleted) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/agent/runs/"+created.Run.ID+"/events?after=0", nil)
	endpoints.StreamEvents(recorder, request, created.Run.ID)
	if recorder.Code != http.StatusOK {
		t.Fatalf("SSE status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if ct := recorder.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("unexpected content type: %s", ct)
	}
	body := recorder.Body.String()
	for _, required := range []string{"event: run_snapshot", "event: agent_event", "id: 1", `"kind":"run_status"`} {
		if !strings.Contains(body, required) {
			t.Fatalf("SSE body missing %q:\n%s", required, body)
		}
	}
	// run_snapshot 不带 id（不推进游标）。
	for _, block := range strings.Split(body, "\n\n") {
		if strings.Contains(block, "event: run_snapshot") && strings.Contains(block, "\nid:") {
			t.Fatalf("run_snapshot must not carry id: %s", block)
		}
	}
	// Last-Event-ID 断点续放：after=1 时不再重放 seq=1。
	replay := httptest.NewRecorder()
	replayReq := httptest.NewRequest(http.MethodGet, "/api/v1/agent/runs/"+created.Run.ID+"/events", nil)
	replayReq.Header.Set("Last-Event-ID", "1")
	endpoints.StreamEvents(replay, replayReq, created.Run.ID)
	if strings.Contains(replay.Body.String(), "id: 1\n") {
		t.Fatalf("replay must skip seq<=1:\n%s", replay.Body.String())
	}
	if !strings.Contains(replay.Body.String(), "event: run_snapshot") {
		t.Fatal("replay should send initial snapshot")
	}
}

func TestSSEBeforeFirstByteErrorUsesJSONEnvelope(t *testing.T) {
	_, endpoints := newHandlerTestService(t)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/agent/runs/missing/events", nil)
	endpoints.StreamEvents(recorder, request, "missing")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", recorder.Code)
	}
	if ct := recorder.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("expected JSON envelope content type, got %s", ct)
	}
	var payload map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil || payload["code"] != float64(1) {
		t.Fatalf("unexpected error envelope: %v body=%s", err, recorder.Body.String())
	}
}

type syncSSERecorder struct {
	mu      sync.Mutex
	headers http.Header
	code    int
	buf     bytes.Buffer
	flushed chan struct{}
}

func newSyncSSERecorder() *syncSSERecorder {
	return &syncSSERecorder{headers: make(http.Header), flushed: make(chan struct{}, 32)}
}

func (r *syncSSERecorder) Header() http.Header { return r.headers }
func (r *syncSSERecorder) WriteHeader(statusCode int) {
	r.mu.Lock()
	r.code = statusCode
	r.mu.Unlock()
}
func (r *syncSSERecorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.Write(p)
}
func (r *syncSSERecorder) Flush() {
	select {
	case r.flushed <- struct{}{}:
	default:
	}
}
func (r *syncSSERecorder) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

// TestSSEStreamsEphemeralAgentDeltaWithoutIDOrCursorAdvance 验证 SSE 实时推送 event: agent_delta：
// 无 id:、不推进 PG 游标、不写 PG 事件表，且后续终态事件正常收敛并关闭流。
func TestSSEStreamsEphemeralAgentDeltaWithoutIDOrCursorAdvance(t *testing.T) {
	db := testdb.OpenTestDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	// 关闭后台自动执行，保持 Run 处于 queued 以便精确注入临时流与取消终态。
	svc := application.NewService(db, application.Ports{
		Workspace: application.WorkspacePorts{Canvas: handlerFakeCanvas{}},
		Media:     application.MediaPorts{Catalog: handlerFakeCatalog{}},
	}, application.Config{InstanceID: "handler-sse-delta"}, logger, nil)
	t.Cleanup(func() { svc.Close(time.Second) })
	endpoints := Endpoints{
		Runs:        svc,
		Actions:     svc,
		Works:       svc,
		Undo:        svc,
		AdminPolicy: svc,
		Memory:      svc.Memory(),
		UserFromContext: func(context.Context) (userprincipal.AuthUser, bool) {
			return userprincipal.AuthUser{ID: "u1"}, true
		},
	}
	// 先创建 Run 并等待无 runtime 的后台尝试收敛，再置回 running 以便稳定注入临时流与取消终态。
	created, err := svc.CreateRun(context.Background(), "u1", agentdto.CreateRunRequest{
		ConversationID: "c-delta", ProjectID: "p1", Prompt: "流式测试", IdempotencyKey: "idem-sse-delta",
		ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	// 等待初始无 runtime 的后台尝试收敛后再将其重置为 running，彻底避免后台协程干扰。
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snap, err := svc.GetRun(context.Background(), "u1", created.Run.ID)
		if err == nil && snap.Status == agentdto.RunStatusFailed {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if err := db.Exec(`UPDATE agent_runs SET status = ?, completed_at = NULL WHERE id = ?`, agentdto.RunStatusRunning, created.Run.ID).Error; err != nil {
		t.Fatal(err)
	}

	rec := newSyncSSERecorder()
	reqCtx, cancelReq := context.WithCancel(context.Background())
	defer cancelReq()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agent/runs/"+created.Run.ID+"/events?after=0", nil).WithContext(reqCtx)

	done := make(chan struct{})
	go func() {
		defer close(done)
		endpoints.StreamEvents(rec, req, created.Run.ID)
	}()

	// 等待初始 run_snapshot 写出，确认 SSE 订阅已经就绪。
	waitUntil := time.Now().Add(2 * time.Second)
	for time.Now().Before(waitUntil) {
		if strings.Contains(rec.String(), "event: run_snapshot") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(rec.String(), "event: run_snapshot") {
		t.Fatalf("SSE 未输出初始 run_snapshot: %s", rec.String())
	}

	// 推送两条临时流式增量（reasoning + text）。
	svc.Broker().PublishDelta(agentdto.EphemeralDelta{RunID: created.Run.ID, MessageID: "msg-sse-1", Kind: "reasoning", Delta: "思考中"})
	svc.Broker().PublishDelta(agentdto.EphemeralDelta{RunID: created.Run.ID, MessageID: "msg-sse-1", Kind: "text", Delta: "你好世界"})

	waitUntil = time.Now().Add(2 * time.Second)
	for time.Now().Before(waitUntil) {
		body := rec.String()
		if strings.Contains(body, `"delta":"思考中"`) && strings.Contains(body, `"delta":"你好世界"`) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 取消 Run 触发终态收敛，StreamEvents 应自动写终态事件 + run_snapshot 并退出。
	if _, err := svc.CancelRun(context.Background(), "u1", created.Run.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		cancelReq()
		t.Fatalf("SSE did not close after CancelRun:\n%s", rec.String())
	}

	body := rec.String()
	deltaBlockCount := 0
	for _, block := range strings.Split(body, "\n\n") {
		if !strings.Contains(block, "event: agent_delta") {
			continue
		}
		deltaBlockCount++
		if strings.Contains(block, "id:") {
			t.Fatalf("agent_delta 绝不能携带 id: 字段推进游标:\n%s", block)
		}
	}
	if deltaBlockCount != 2 {
		t.Fatalf("期望收到 2 条 event: agent_delta，实际 %d:\n%s", deltaBlockCount, body)
	}
	if !strings.Contains(body, `"kind":"run_cancelled"`) {
		t.Fatalf("终态检查点 run_cancelled 缺失:\n%s", body)
	}
}

func TestUndoCanvasStepHandlerAndLegacyDecideUndoRejected(t *testing.T) {
	_, endpoints := newHandlerTestService(t)

	// 未登录访问撤销端点返回 401。
	unauth := endpoints
	unauth.UserFromContext = nil
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/runs/r1/undo", strings.NewReader(`{"stepId":"s1","expectedSnapshotHash":"`+strings.Repeat("a", 64)+`"}`))
	unauth.UndoCanvasStep(rec, req, "r1")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized undo status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 非法哈希返回 400 invalid_argument。
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/agent/runs/r1/undo", strings.NewReader(`{"stepId":"s1","expectedSnapshotHash":"not-hex"}`))
	endpoints.UndoCanvasStep(rec, req, "r1")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_argument"`) {
		t.Fatalf("invalid hash expected 400 invalid_argument, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 旧双轨 POST /api/v1/agent/actions/decide 传 decision="undo" 返回 400 invalid_argument。
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/agent/actions/decide", strings.NewReader(`{"approvalId":"ap1","projectId":"p1","conversationId":"c1","version":1,"digest":"d","idempotencyKey":"k","decision":"undo"}`))
	endpoints.DecideAction(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_argument"`) {
		t.Fatalf("legacy decide undo expected 400 invalid_argument, got %d body=%s", rec.Code, rec.Body.String())
	}
}
