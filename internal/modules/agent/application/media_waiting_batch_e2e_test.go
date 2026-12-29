package application

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/agent/application/mediabatch"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/testutil/testdb"
)

// asyncMediaStub 模拟真实异步媒体任务生命周期：建单返回 running，随后外部状态切换并经 NotifyTaskDone 零轮询唤醒。
type asyncMediaStub struct {
	db      *gorm.DB
	mu      sync.Mutex
	seq     atomic.Int32
	tasks   map[string]*agentdto.MediaTaskResult
	byNode  map[string]string
	quoteFn func(req agentdto.MediaTaskRequest) agentdto.MediaPrice
	// onCreateSubmit 允许测试在建单提交阶段拦截并发控制或断言。
	onCreateSubmit func(req agentdto.MediaTaskRequest, taskID string)
}

func newAsyncMediaStub(db *gorm.DB) *asyncMediaStub {
	return &asyncMediaStub{
		db:     db,
		tasks:  map[string]*agentdto.MediaTaskResult{},
		byNode: map[string]string{},
	}
}

func (m *asyncMediaStub) QuoteMedia(_ context.Context, req agentdto.MediaTaskRequest) (agentdto.MediaPrice, error) {
	if m.quoteFn != nil {
		return m.quoteFn(req), nil
	}
	return agentdto.MediaPrice{
		Amount: 200_000, ReservedAmount: 200_000, AuthorizedHoldLimit: 200_000, ChargeLimit: 200_000,
		Model: "img-v1", Channel: "ch-1", Tier: "t1", Version: 1,
	}, nil
}

func (m *asyncMediaStub) CreateAndWaitTask(_ context.Context, req agentdto.MediaTaskRequest, onTask func(string)) (agentdto.MediaTaskResult, error) {
	if req.Consume != nil {
		if err := m.db.Transaction(func(tx *gorm.DB) error { return req.Consume(tx) }); err != nil {
			return agentdto.MediaTaskResult{}, err
		}
	}
	taskID := fmt.Sprintf("task-async-%d", m.seq.Add(1))
	m.mu.Lock()
	m.tasks[taskID] = &agentdto.MediaTaskResult{
		TaskID: taskID,
		Status: "running",
	}
	m.byNode[req.NodeID+"\x00"+req.ClientTaskID] = taskID
	hook := m.onCreateSubmit
	m.mu.Unlock()
	if onTask != nil {
		onTask(taskID)
	}
	if hook != nil {
		hook(req, taskID)
	}
	return agentdto.MediaTaskResult{
		TaskID: taskID,
		Status: "running",
	}, nil
}

func (m *asyncMediaStub) AgentMediaTaskID(_ context.Context, _, _, nodeID, attemptID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id, ok := m.byNode[nodeID+"\x00"+attemptID]; ok {
		return id, nil
	}
	return "", fmt.Errorf("未找到任务: %s/%s", nodeID, attemptID)
}

func (m *asyncMediaStub) GetTask(_ context.Context, _, taskID string) (agentdto.MediaTaskResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.tasks[taskID]
	if !ok {
		return agentdto.MediaTaskResult{}, fmt.Errorf("task not found: %s", taskID)
	}
	return *row, nil
}

func (m *asyncMediaStub) setSucceeded(taskID, storageKey string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tasks[taskID] = &agentdto.MediaTaskResult{
		TaskID: taskID,
		Status: "succeeded",
		Result: map[string]any{
			"media": []any{map[string]any{
				"content":    "/api/resources/" + storageKey + "/file",
				"storageKey": storageKey,
				"mimeType":   "image/png",
				"width":      512,
				"height":     512,
				"bytes":      2048,
			}},
		},
	}
}

func (m *asyncMediaStub) setFailed(taskID, errMsg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tasks[taskID] = &agentdto.MediaTaskResult{
		TaskID:    taskID,
		Status:    "failed",
		ErrorCode: "upstream_failed",
		Error:     errMsg,
	}
}

func waitCondition(t *testing.T, timeout time.Duration, desc string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("等待条件超时（%s）", desc)
}

func newAsyncTestServiceOnDB(t *testing.T, db *gorm.DB, canvas *fakeCanvas, media *asyncMediaStub) *Service {
	t.Helper()
	ports := Ports{
		Execution: ExecutionPorts{
			ModelStep: &fakeModelStep{},
			Skills:    &fakeSkills{},
		},
		Workspace: WorkspacePorts{
			Canvas: canvas,
		},
		Media: MediaPorts{
			Catalog: &fakeCatalog{},
			Media:   media,
			Usage:   &fakeTurnUsage{},
		},
	}
	svc := NewService(db, ports, Config{
		InstanceID:       "e2e-instance",
		LeaseTTL:         30 * time.Second,
		LeaseHeartbeat:   5 * time.Second,
		RecoveryInterval: time.Minute,
		CleanupInterval:  time.Hour,
		RunRetention:     24 * time.Hour,
		RunTimeout:       5 * time.Minute,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	t.Cleanup(func() { svc.Close(2 * time.Second) })
	return svc
}

func insertE2EActiveRun(t *testing.T, svc *Service, runID, convID string) {
	t.Helper()
	now := time.Now().UTC()
	leaseExp := now.Add(time.Minute)
	budgetExp := now.Add(time.Hour)
	run := &agentdto.AgentRun{
		ID: runID, UserID: "u1", ProjectID: "p1", ConversationID: convID,
		Status: agentdto.RunStatusRunning, IdempotencyKey: "idem-" + runID, RequestHash: "hash-" + runID,
		AgentTurnID: "turn-" + runID, MaxCredits: 50, MaxSteps: 10,
		BudgetVersion: 1, BudgetPermissionVersion: 0, BudgetExpiresAt: &budgetExp,
		StateJSON: testStateJSON(t, &runState{Prompt: "e2e", Model: defaultResolvedModel(agentdto.ModelSelection{})}),
		Revision:  1, LeaseOwner: "owner-1", LeaseEpoch: 1, LeaseExpiresAt: &leaseExp,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := svc.store.CreateRun(context.Background(), run); err != nil {
		t.Fatalf("create run %s: %v", runID, err)
	}
}

// TestAutoAndManualMediaWaitingMediaFlow 验证真实 PostgreSQL 下单张异步媒体的完整 waiting_media 闭环：
//  1. auto 模式自动建单挂入 waiting_media + MediaWaiterPool + NotifyTaskDone 零轮询即时唤醒；
//  2. request_approval 人工批准后异步建单同样原位晋升为 waiting_media 并由 NotifyTaskDone 唤醒；
//  3. CancelRun 绝不调 CancelTask；服务重启后 Recovery 从 Attempt.Receipt 解析真实 taskID 挂回观察池，
//     静默回写画布且绝不唤醒已取消 Run。
func TestAutoAndManualMediaWaitingMediaFlow(t *testing.T) {
	ctx := context.Background()

	t.Run("auto mode waiting_media and zero-polling NotifyTaskDone wake", func(t *testing.T) {
		db := testdb.OpenTestDB(t)
		canvas := newFakeCanvas()
		media := newAsyncMediaStub(db)
		svc := newAsyncTestServiceOnDB(t, db, canvas, media)
		// 禁止后台自动执行 Pi，避免无 Node 运行时干扰状态断言。
		svc.closed.Store(true)

		if _, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
			ProjectID: "p1", ConversationID: "conv-auto", Mode: "auto", MaxCreditsMicrocredits: 50_000_000,
		}, true); err != nil {
			t.Fatalf("set auto permission: %v", err)
		}
		insertE2EActiveRun(t, svc, "run-auto-1", "conv-auto")
		// 同步 BudgetPermissionVersion=1 与当前权限版本匹配。
		if err := db.Model(&agentmodel.AgentRun{}).Where("id = ?", "run-auto-1").Update("budget_permission_version", 1).Error; err != nil {
			t.Fatal(err)
		}

		resp, err := svc.HandleTool(ctx, testFence("run-auto-1"), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: "run-auto-1", CallID: "call-auto-1", Name: "generate_image",
			Arguments: json.RawMessage(`{"prompt":"赛博雨夜街头","sourceNodeIds":[]}`),
		})
		if err != nil {
			t.Fatalf("HandleTool generate_image failed: %v", err)
		}
		if !resp.Terminate || resp.Details["pendingCode"] != agentdto.ToolPendingWaitingMedia {
			t.Fatalf("expected pending waiting_media with terminate=true, got %+v", resp)
		}
		taskID := stringValue(resp.Details["taskId"])
		nodeID := stringValue(resp.Details["nodeId"])
		if taskID == "" || nodeID == "" {
			t.Fatalf("missing taskId/nodeId in pending details: %+v", resp.Details)
		}

		// Pi 正常退出后 completeRun 将 Run park 至 waiting_media 且不报 ErrStaleLease。
		if err := svc.completeRun("run-auto-1", "owner-1", 1); err != nil {
			t.Fatalf("completeRun park waiting_media failed: %v", err)
		}
		run, found, err := svc.store.GetRun(ctx, "run-auto-1")
		if err != nil || !found || run.Status != agentdto.RunStatusWaitingMedia || run.LeaseOwner != "" {
			t.Fatalf("expected parked waiting_media with released lease, got %+v err=%v", run, err)
		}
		w, wFound, err := svc.store.GetWaitingCallByID(ctx, run.WaitingCallID)
		if err != nil || !wFound || w.Kind != agentdto.WaitingCallKindMedia || w.TaskID != taskID {
			t.Fatalf("unexpected waiting call: %+v found=%v err=%v", w, wFound, err)
		}
		if svc.mediaWaiters.ActiveCount() != 1 {
			t.Fatalf("expected 1 active media waiter, got %d", svc.mediaWaiters.ActiveCount())
		}

		// 模拟上游完成并零轮询 NotifyTaskDone 推送。
		media.setSucceeded(taskID, "sk-auto-done")
		svc.NotifyTaskDone(taskID)

		waitCondition(t, 2*time.Second, "auto run woken to queued", func() bool {
			r, ok, _ := svc.store.GetRun(ctx, "run-auto-1")
			return ok && r != nil && r.Status == agentdto.RunStatusQueued
		})
		proj, _ := canvas.GetProject(ctx, "u1", "p1")
		node := testFindNode(proj.Nodes, nodeID)
		if node == nil || stringValue(mapFieldAny(node, "metadata")["status"]) != "success" || stringValue(mapFieldAny(node, "metadata")["storageKey"]) != "sk-auto-done" {
			t.Fatalf("canvas node not written back: %+v", node)
		}
		wAfter, _, _ := svc.store.GetWaitingCallByID(ctx, w.ID)
		if wAfter.Status != agentdto.WaitingCallStatusReady {
			t.Fatalf("expected waiting call ready, got %+v", wAfter)
		}
	})

	t.Run("manual approval promotes to waiting_media and wakes on NotifyTaskDone", func(t *testing.T) {
		db := testdb.OpenTestDB(t)
		canvas := newFakeCanvas()
		media := newAsyncMediaStub(db)
		svc := newAsyncTestServiceOnDB(t, db, canvas, media)
		svc.closed.Store(true)

		insertE2EActiveRun(t, svc, "run-manual-1", "conv-manual")
		resp, err := svc.HandleTool(ctx, testFence("run-manual-1"), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: "run-manual-1", CallID: "call-manual-1", Name: "generate_image",
			Arguments: json.RawMessage(`{"prompt":"古典水墨山峰","sourceNodeIds":[]}`),
		})
		if err != nil || !resp.Terminate || resp.Details["pendingCode"] != agentdto.ToolPendingWaitingApproval {
			t.Fatalf("expected waiting_approval, got %+v err=%v", resp, err)
		}
		if err := svc.completeRun("run-manual-1", "owner-1", 1); err != nil {
			t.Fatalf("park waiting_approval failed: %v", err)
		}
		cards, err := svc.ListActions(ctx, "u1", "p1", "conv-manual")
		if err != nil || len(cards) != 1 {
			t.Fatalf("list actions failed: %+v err=%v", cards, err)
		}
		card := cards[0]
		decided, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
			ApprovalID: card.Approval.ID, ProjectID: "p1", ConversationID: "conv-manual",
			Version: card.Intent.Version, Digest: card.Intent.Digest, Decision: "approved", Key: "dec-manual-1",
		})
		if err != nil {
			t.Fatalf("DecideAction approved failed: %v", err)
		}
		if decided.Attempt.State != agentdto.AttemptStateRunning {
			t.Fatalf("expected attempt running after async submit, got %+v", decided.Attempt)
		}
		taskID := extractRunningTaskID(decided)
		if taskID == "" {
			t.Fatalf("expected real taskId in receipt: %s", decided.Attempt.Receipt)
		}
		run, _, _ := svc.store.GetRun(ctx, "run-manual-1")
		if run.Status != agentdto.RunStatusWaitingMedia {
			t.Fatalf("expected run promoted to waiting_media, got %s", run.Status)
		}
		w, _, _ := svc.store.GetWaitingCallByID(ctx, run.WaitingCallID)
		if w == nil || w.Kind != agentdto.WaitingCallKindMedia || w.TaskID != taskID {
			t.Fatalf("expected waiting call promoted to media with taskId=%s, got %+v", taskID, w)
		}
		// 验证持久化工具调用快照已原位从 waiting_approval 推进到 waiting_media。
		var toolCall agentmodel.AgentToolCall
		if err := db.Where("run_id = ? AND call_id = ?", "run-manual-1", "call-manual-1").First(&toolCall).Error; err != nil {
			t.Fatalf("query persisted tool call failed: %v", err)
		}
		if toolCall.Status != agentdto.ToolStatusPending {
			t.Fatalf("expected tool call status pending, got %s", toolCall.Status)
		}
		var persistedResult map[string]any
		if err := json.Unmarshal([]byte(toolCall.ResultJSON), &persistedResult); err != nil {
			t.Fatalf("unmarshal persisted tool result failed: %v", err)
		}
		if stringValue(persistedResult["pendingCode"]) != agentdto.ToolPendingWaitingMedia || stringValue(persistedResult["taskId"]) != taskID || stringValue(persistedResult["kind"]) != agentdto.WaitingCallKindMedia {
			t.Fatalf("expected persisted tool call promoted to waiting_media with taskId=%s, got %+v", taskID, persistedResult)
		}
		// 验证事件流中按序发出了 tool_pending(waiting_media) -> waiting_call(media) -> run_status(waiting_media)。
		events, err := svc.store.ListEventsAfter(ctx, "run-manual-1", 0, 100)
		if err != nil {
			t.Fatalf("ListEventsAfter failed: %v", err)
		}
		var toolPendingMediaSeq, waitingMediaSeq, runStatusMediaSeq int64
		for _, ev := range events {
			var payload map[string]any
			_ = json.Unmarshal([]byte(ev.PayloadJSON), &payload)
			switch ev.Kind {
			case agentdto.EventToolPending:
				if stringValue(payload["code"]) == agentdto.ToolPendingWaitingMedia && stringValue(payload["taskId"]) == taskID && stringValue(payload["kind"]) == agentdto.WaitingCallKindMedia {
					toolPendingMediaSeq = ev.Sequence
				}
			case agentdto.EventWaitingCall:
				if stringValue(payload["kind"]) == agentdto.WaitingCallKindMedia && stringValue(payload["taskId"]) == taskID {
					waitingMediaSeq = ev.Sequence
				}
			case agentdto.EventRunStatus:
				if stringValue(payload["status"]) == agentdto.RunStatusWaitingMedia {
					runStatusMediaSeq = ev.Sequence
				}
			}
		}
		if toolPendingMediaSeq == 0 || waitingMediaSeq == 0 || runStatusMediaSeq == 0 || !(toolPendingMediaSeq < waitingMediaSeq && waitingMediaSeq < runStatusMediaSeq) {
			t.Fatalf("expected ordered waiting_media events, got tool_pending=%d waiting_call=%d run_status=%d", toolPendingMediaSeq, waitingMediaSeq, runStatusMediaSeq)
		}
		// 验证刷新页面时的 Run 快照投影同样返回 waiting_media，避免刷新后回退成 waiting_approval。
		snap, err := svc.GetRun(ctx, "u1", "run-manual-1")
		if err != nil || snap == nil || snap.Projection == nil {
			t.Fatalf("GetRun snapshot failed: snap=%+v err=%v", snap, err)
		}
		var projectedWaitingMedia bool
		for _, item := range snap.Projection.Tools {
			if item.Kind == agentdto.EventToolPending {
				raw, _ := json.Marshal(item.Payload)
				var p agentdto.ToolPendingPayload
				_ = json.Unmarshal(raw, &p)
				if p.CallID == "call-manual-1" && p.Code == agentdto.ToolPendingWaitingMedia && p.TaskID == taskID && p.Kind == agentdto.WaitingCallKindMedia {
					projectedWaitingMedia = true
				}
			}
		}
		if !projectedWaitingMedia {
			t.Fatalf("expected snapshot projection tool_pending(waiting_media), got %+v", snap.Projection.Tools)
		}

		media.setSucceeded(taskID, "sk-manual-done")
		svc.NotifyTaskDone(taskID)
		waitCondition(t, 2*time.Second, "manual run woken to queued", func() bool {
			r, ok, _ := svc.store.GetRun(ctx, "run-manual-1")
			return ok && r != nil && r.Status == agentdto.RunStatusQueued
		})
	})

	t.Run("CancelRun never cancels task and restart recovery watches real taskID silently", func(t *testing.T) {
		db := testdb.OpenTestDB(t)
		canvas := newFakeCanvas()
		media := newAsyncMediaStub(db)
		svc := newAsyncTestServiceOnDB(t, db, canvas, media)
		svc.closed.Store(true)

		if _, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
			ProjectID: "p1", ConversationID: "conv-stop", Mode: "auto", MaxCreditsMicrocredits: 50_000_000,
		}, true); err != nil {
			t.Fatal(err)
		}
		insertE2EActiveRun(t, svc, "run-stop-1", "conv-stop")
		if err := db.Model(&agentmodel.AgentRun{}).Where("id = ?", "run-stop-1").Update("budget_permission_version", 1).Error; err != nil {
			t.Fatal(err)
		}

		resp, err := svc.HandleTool(ctx, testFence("run-stop-1"), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: "run-stop-1", CallID: "call-stop-1", Name: "generate_image",
			Arguments: json.RawMessage(`{"prompt":"宇航员漂浮深空","sourceNodeIds":[]}`),
		})
		if err != nil {
			t.Fatalf("HandleTool failed: %v", err)
		}
		taskID := stringValue(resp.Details["taskId"])
		nodeID := stringValue(resp.Details["nodeId"])
		if err := svc.completeRun("run-stop-1", "owner-1", 1); err != nil {
			t.Fatalf("park waiting_media failed: %v", err)
		}

		// 用户停止 Agent：MediaTaskPort 已物理移除 CancelTask，仅取消 Run 编排。
		cancelledSnap, err := svc.CancelRun(ctx, "u1", "run-stop-1")
		if err != nil || cancelledSnap.Status != agentdto.RunStatusCancelled {
			t.Fatalf("CancelRun failed: snap=%+v err=%v", cancelledSnap, err)
		}
		// 模拟服务重启：关闭旧实例并新建实例挂接同一 PG 库。
		svc.Close(time.Second)

		// 将 Attempt.UpdatedAt 调早 10 秒满足 RecoveryCards 选取条件。
		if err := db.Model(&agentmodel.ExecutionAttempt{}).Where("state = ?", agentdto.AttemptStateRunning).
			Update("updated_at", time.Now().UTC().Add(-10*time.Second)).Error; err != nil {
			t.Fatal(err)
		}
		svc2 := newAsyncTestServiceOnDB(t, db, canvas, media)
		svc2.closed.Store(true)
		svc2.observePendingDeliveries(ctx, time.Now().UTC())
		if svc2.mediaWaiters.ActiveCount() != 1 {
			t.Fatalf("expected restarted service to re-attach running task to mediaWaiters, active=%d", svc2.mediaWaiters.ActiveCount())
		}

		// 上游任务完成后经 NotifyTaskDone 静默回写画布，绝不唤醒已取消 Run。
		media.setSucceeded(taskID, "sk-silent-after-restart")
		svc2.NotifyTaskDone(taskID)

		waitCondition(t, 2*time.Second, "silent canvas writeback after restart", func() bool {
			proj, _ := canvas.GetProject(ctx, "u1", "p1")
			node := testFindNode(proj.Nodes, nodeID)
			return node != nil && stringValue(mapFieldAny(node, "metadata")["storageKey"]) == "sk-silent-after-restart"
		})
		runAfter, _, _ := svc2.store.GetRun(ctx, "run-stop-1")
		if runAfter.Status != agentdto.RunStatusCancelled {
			t.Fatalf("cancelled run must never be woken, got %s", runAfter.Status)
		}
	})
}

// TestMediaBatchApprovalCanaryConcurrencyControlAndStop 验证真实 PostgreSQL + 真实画布 metadata/position 结构下的完整批量媒体编排闭环：
//  1. generate_media_batch 预检生成单审批卡（Command 含完整前端可读字段）；
//  2. ReviseAction 批量重报价生成全新 ID 与递增版本（无主键冲突且同步更新 batch.approval_id）；
//  3. 批准后 canary 试跑第 1 条 + NotifyTaskDone 零轮询推送 media_batch_progress 并唤醒 Run；
//  4. media_batch_control(continue) 新建等待行并发推进剩余条目并被 GetActiveWaitingCallByBatch 精准唤醒；
//  5. media_batch_control(retry) 失败项原位合法 patch_node（带完整 before + metadata.*），成功项旁建节点并复制入边；
//  6. CancelRun 仅取消 pending 项、保留已 submitted 项静默回写画布且绝不唤醒已取消 Run。
func TestMediaBatchApprovalCanaryConcurrencyControlAndStop(t *testing.T) {
	ctx := context.Background()
	db := testdb.OpenTestDB(t)

	canvas := newFakeCanvas()
	canvas.project.Nodes = []map[string]any{
		{
			"id": "ref-style", "type": "image", "title": "风格参考图",
			"position": map[string]any{"x": 0.0, "y": 0.0}, "width": 260.0, "height": 260.0,
			"metadata": map[string]any{"storageKey": "sk-style-ref", "content": "/api/resources/sk-style-ref/file", "mimeType": "image/png", "status": "success"},
		},
		{
			"id": "ph-0", "type": "image", "title": "分镜0",
			"position": map[string]any{"x": 360.0, "y": 0.0}, "width": 300.0, "height": 300.0,
			"metadata": map[string]any{"prompt": "分镜0提示词", "status": "idle", "locked": false},
		},
		{
			"id": "ph-1", "type": "image", "title": "分镜1",
			"position": map[string]any{"x": 360.0, "y": 360.0}, "width": 300.0, "height": 300.0,
			"metadata": map[string]any{"prompt": "分镜1提示词", "status": "idle", "locked": false},
		},
		{
			"id": "ph-2", "type": "image", "title": "分镜2",
			"position": map[string]any{"x": 360.0, "y": 720.0}, "width": 300.0, "height": 300.0,
			"metadata": map[string]any{"prompt": "分镜2提示词", "status": "idle", "locked": false},
		},
	}
	canvas.project.Connections = []map[string]any{
		{"id": "conn-ref-0", "fromNodeId": "ref-style", "toNodeId": "ph-0", "role": "style"},
		{"id": "conn-ref-2", "fromNodeId": "ref-style", "toNodeId": "ph-2", "role": "style"},
	}

	media := newAsyncMediaStub(db)
	media.quoteFn = func(req agentdto.MediaTaskRequest) agentdto.MediaPrice {
		if req.Selection.LogicalModelID == "img-pro" {
			return agentdto.MediaPrice{
				Amount: 300_000, ReservedAmount: 300_000, AuthorizedHoldLimit: 300_000, ChargeLimit: 300_000,
				Model: "img-pro", LogicalModelID: "img-pro", Channel: "ch-1", Tier: "t2", Version: 1,
			}
		}
		return agentdto.MediaPrice{
			Amount: 150_000, ReservedAmount: 150_000, AuthorizedHoldLimit: 150_000, ChargeLimit: 150_000,
			Model: "img-std", LogicalModelID: "img-std", Channel: "ch-1", Tier: "t1", Version: 1,
		}
	}

	svc := newAsyncTestServiceOnDB(t, db, canvas, media)
	svc.closed.Store(true)
	insertE2EActiveRun(t, svc, "run-batch-1", "conv-batch")

	// 1) generate_media_batch 预检生成单张审批卡。
	batchArgs := json.RawMessage(`{
		"mode": "image",
		"concurrency": 2,
		"canary": true,
		"maxRetriesPerItem": 1,
		"logicalModelId": "img-std",
		"size": "1024x1024",
		"items": [
			{"nodeId": "ph-0"},
			{"nodeId": "ph-1"},
			{"nodeId": "ph-2"}
		]
	}`)
	resp, err := svc.HandleTool(ctx, testFence("run-batch-1"), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: "run-batch-1", CallID: "call-batch-1", Name: "generate_media_batch",
		Arguments: batchArgs,
	})
	if err != nil || !resp.Terminate || resp.Details["pendingCode"] != agentdto.ToolPendingWaitingApproval {
		t.Fatalf("expected waiting_approval for batch, got %+v err=%v", resp, err)
	}
	batchID := stringValue(resp.Details["batchId"])
	if batchID == "" {
		t.Fatalf("missing batchId in pending details: %+v", resp.Details)
	}
	if err := svc.completeRun("run-batch-1", "owner-1", 1); err != nil {
		t.Fatalf("park waiting_approval failed: %v", err)
	}
	cards, err := svc.ListActions(ctx, "u1", "p1", "conv-batch")
	if err != nil || len(cards) != 1 {
		t.Fatalf("expected 1 batch approval card, got %d err=%v", len(cards), err)
	}
	oldCard := cards[0]
	var cmdObj map[string]any
	if err := json.Unmarshal([]byte(oldCard.Intent.Command), &cmdObj); err != nil {
		t.Fatalf("invalid batch command json: %v", err)
	}
	for _, field := range []string{"batchId", "mode", "totalItems", "concurrency", "canary", "capMicrocredits", "summary", "displayModelName", "selection", "args", "items"} {
		if _, ok := cmdObj[field]; !ok {
			t.Fatalf("batch approval command missing frontend field %q: %+v", field, cmdObj)
		}
	}
	if _, leaked := cmdObj["model"]; leaked {
		t.Fatalf("batch approval command must not expose ambiguous 'model' field: %+v", cmdObj)
	}
	selObj, _ := cmdObj["selection"].(map[string]any)
	if selObj["logicalModelId"] != "img-std" {
		t.Fatalf("expected selection.logicalModelId=img-std, got %+v", selObj)
	}

	// 2) ReviseAction 批量重报价切换至 img-pro：验证新 ID、新版本、无主键冲突与新封顶。
	revisedCard, err := svc.ReviseAction(ctx, "u1", agentdto.ActionEditRequest{
		ApprovalID:     oldCard.Approval.ID,
		ProjectID:      "p1",
		ConversationID: "conv-batch",
		Version:        oldCard.Intent.Version,
		Digest:         oldCard.Intent.Digest,
		Args:           map[string]any{"logicalModelId": "img-pro"},
	})
	if err != nil {
		t.Fatalf("ReviseAction batch failed: %v", err)
	}
	if revisedCard.Intent.ID == oldCard.Intent.ID || revisedCard.Approval.ID == oldCard.Approval.ID || revisedCard.Attempt.ID == oldCard.Attempt.ID {
		t.Fatalf("revised batch card must have fresh IDs: old=%+v new=%+v", oldCard, revisedCard)
	}
	if revisedCard.Intent.Version != oldCard.Intent.Version+1 {
		t.Fatalf("expected version %d, got %d", oldCard.Intent.Version+1, revisedCard.Intent.Version)
	}
	var revisedCmd map[string]any
	_ = json.Unmarshal([]byte(revisedCard.Intent.Command), &revisedCmd)
	revisedSel, _ := revisedCmd["selection"].(map[string]any)
	if revisedCmd["displayModelName"] != "img-pro" || revisedSel["logicalModelId"] != "img-pro" || int64(revisedCmd["capMicrocredits"].(float64)) != 1_800_000 {
		t.Fatalf("unexpected revised batch command: %+v", revisedCmd)
	}

	// 3) 批准新卡：启动 canary 试跑第 1 条（ph-0）。
	if _, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: revisedCard.Approval.ID, ProjectID: "p1", ConversationID: "conv-batch",
		Version: revisedCard.Intent.Version, Digest: revisedCard.Intent.Digest, Decision: "approved", Key: "dec-batch-ok",
	}); err != nil {
		t.Fatalf("DecideAction approve batch failed: %v", err)
	}
	var task0 string
	waitCondition(t, 2*time.Second, "canary item 0 submitted", func() bool {
		b, ok, _ := svc.store.GetMediaBatch(ctx, batchID)
		if !ok || b == nil {
			return false
		}
		its, _ := mediabatch.DecodeItems(b.ItemsJSON)
		if len(its) == 3 && its[0].Status == agentdto.MediaBatchItemFailed {
			t.Fatalf("canary item 0 unexpectedly failed: err=%q item=%+v", its[0].Error, its[0])
		}
		if len(its) == 3 && its[0].Status == agentdto.MediaBatchItemSubmitted && its[1].Status == agentdto.MediaBatchItemPending {
			task0 = its[0].TaskID
			return task0 != ""
		}
		return false
	})

	// 零轮询通知第 1 条完成 -> 停 canary_done，发 media_batch_progress 事件并唤醒 Run。
	media.setSucceeded(task0, "sk-batch-0")
	svc.NotifyTaskDone(task0)

	waitCondition(t, 2*time.Second, "canary_done wake run", func() bool {
		b, ok, _ := svc.store.GetMediaBatch(ctx, batchID)
		r, rOk, _ := svc.store.GetRun(ctx, "run-batch-1")
		return ok && rOk && b.Phase == agentdto.MediaBatchPhaseCanaryDone && r.Status == agentdto.RunStatusQueued
	})
	events, _, err := svc.ListEventsAfter(ctx, "run-batch-1", 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	hasBatchProgress := false
	for _, ev := range events {
		if ev.Kind == agentdto.EventMediaBatchProgress {
			hasBatchProgress = true
			break
		}
	}
	if !hasBatchProgress {
		t.Fatal("expected media_batch_progress event in run event stream")
	}

	// 4) 模拟 Pi 恢复拿新租约（epoch=2），调 media_batch_control(continue) 并发推进第 2、3 条。
	now := time.Now().UTC()
	claimed, ok, err := svc.store.ClaimRunLease(ctx, "run-batch-1", "owner-2", now, time.Minute, agentdto.RunStatusRunning)
	if err != nil || !ok || claimed == nil {
		t.Fatalf("claim lease for continue failed: ok=%v err=%v", ok, err)
	}
	// 先模拟完成旧等待恢复（标记 consumed 以便 continue 新建等待行）。
	if prevW, found, _ := svc.store.GetWaitingCallByID(ctx, claimed.WaitingCallID); found && prevW != nil {
		_, _ = svc.store.ClaimWaitingCallResume(ctx, prevW.ID, prevW.FormID, prevW.FormVersion, claimed.LeaseEpoch, now)
		_, _ = svc.store.MarkWaitingCallInjected(ctx, prevW.ID, prevW.FormID, prevW.FormVersion, claimed.LeaseEpoch, 1, now)
		_, _ = svc.store.MarkWaitingCallConsumed(ctx, prevW.ID, prevW.FormID, prevW.FormVersion, claimed.LeaseEpoch, now)
	}
	fence2 := runFenceFromRun(claimed)
	ctrlResp, err := svc.HandleTool(ctx, fence2, agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: "run-batch-1", CallID: "call-continue-1", Name: "media_batch_control",
		Arguments: json.RawMessage(`{"action":"continue"}`),
	})
	if err != nil || !ctrlResp.Terminate || ctrlResp.Details["pendingCode"] != agentdto.ToolPendingWaitingMedia {
		t.Fatalf("continue control tool failed: %+v err=%v", ctrlResp, err)
	}
	if err := svc.completeRun("run-batch-1", claimed.LeaseOwner, claimed.LeaseEpoch); err != nil {
		t.Fatalf("park after continue failed: %v", err)
	}
	var task1, task2 string
	waitCondition(t, 2*time.Second, "items 1 & 2 submitted concurrently", func() bool {
		b, ok, _ := svc.store.GetMediaBatch(ctx, batchID)
		if !ok {
			return false
		}
		its, _ := mediabatch.DecodeItems(b.ItemsJSON)
		if its[1].Status == agentdto.MediaBatchItemSubmitted && its[2].Status == agentdto.MediaBatchItemSubmitted {
			task1, task2 = its[1].TaskID, its[2].TaskID
			return task1 != "" && task2 != ""
		}
		return false
	})

	// 设第 2 条失败、第 3 条成功 -> 零轮询通知 -> 通过 GetActiveWaitingCallByBatch 唤醒新等待行。
	media.setFailed(task1, "生成质量异常")
	media.setSucceeded(task2, "sk-batch-2")
	svc.NotifyTaskDone(task1)
	svc.NotifyTaskDone(task2)

	waitCondition(t, 2*time.Second, "batch done and run woken via new waiting call", func() bool {
		b, ok, _ := svc.store.GetMediaBatch(ctx, batchID)
		r, rOk, _ := svc.store.GetRun(ctx, "run-batch-1")
		return ok && rOk && b.Phase == agentdto.MediaBatchPhaseDone && r.Status == agentdto.RunStatusQueued
	})

	// 5) 模拟 Pi 恢复拿新租约（epoch=3），先将批次 concurrency 调为 1 以便测试 retry 中途停止保留 submitted / 取消 pending。
	if bNow, _, _ := svc.store.GetMediaBatch(ctx, batchID); bNow != nil {
		_, _ = svc.store.UpdateMediaBatchCAS(ctx, batchID, bNow.Revision, map[string]any{"concurrency": 1})
	}
	claimed3, ok, err := svc.store.ClaimRunLease(ctx, "run-batch-1", "owner-3", time.Now().UTC(), time.Minute, agentdto.RunStatusRunning)
	if err != nil || !ok || claimed3 == nil {
		t.Fatalf("claim lease for retry failed: ok=%v err=%v", ok, err)
	}
	if prevW, found, _ := svc.store.GetWaitingCallByID(ctx, claimed3.WaitingCallID); found && prevW != nil {
		_, _ = svc.store.ClaimWaitingCallResume(ctx, prevW.ID, prevW.FormID, prevW.FormVersion, claimed3.LeaseEpoch, time.Now().UTC())
		_, _ = svc.store.MarkWaitingCallInjected(ctx, prevW.ID, prevW.FormID, prevW.FormVersion, claimed3.LeaseEpoch, 2, time.Now().UTC())
		_, _ = svc.store.MarkWaitingCallConsumed(ctx, prevW.ID, prevW.FormID, prevW.FormVersion, claimed3.LeaseEpoch, time.Now().UTC())
	}
	opsBeforeRetry := len(canvas.allOps())
	retryResp, err := svc.HandleTool(ctx, runFenceFromRun(claimed3), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: "run-batch-1", CallID: "call-retry-1", Name: "media_batch_control",
		Arguments: json.RawMessage(`{"action":"retry","items":[{"index":1,"prompt":"失败项修正词"},{"index":2,"prompt":"成功项旁建重试词"}]}`),
	})
	if err != nil || !retryResp.Terminate {
		t.Fatalf("retry control tool failed: %+v err=%v", retryResp, err)
	}
	if err := svc.completeRun("run-batch-1", claimed3.LeaseOwner, claimed3.LeaseEpoch); err != nil {
		t.Fatalf("park after retry failed: %v", err)
	}

	// 校验 retry 生成了合法画布操作：失败项 patch_node(带 before + metadata.*)，成功项 create_node(带 position/metadata) + create_connection 复制入边。
	newOps := canvas.allOps()[opsBeforeRetry:]
	var sawPatchFailed, sawCreateClone, sawCopiedConn bool
	var clonedNodeID string
	for _, op := range newOps {
		switch stringValue(op["type"]) {
		case "patch_node":
			if stringValue(op["id"]) == "ph-1" {
				patch, _ := op["patch"].(map[string]any)
				before, _ := op["before"].(map[string]any)
				if patch["metadata.status"] == "idle" && patch["metadata.prompt"] == "失败项修正词" && len(before) == len(patch) {
					sawPatchFailed = true
				}
			}
		case "create_node":
			node, _ := op["node"].(map[string]any)
			pos, _ := node["position"].(map[string]any)
			meta, _ := node["metadata"].(map[string]any)
			if pos != nil && meta != nil && meta["prompt"] == "成功项旁建重试词" {
				sawCreateClone = true
				clonedNodeID = stringValue(node["id"])
			}
		case "create_connection":
			conn, _ := op["connection"].(map[string]any)
			if stringValue(conn["fromNodeId"]) == "ref-style" && strings.HasPrefix(stringValue(conn["toNodeId"]), "node-") {
				sawCopiedConn = true
			}
		}
	}
	if !sawPatchFailed || !sawCreateClone || !sawCopiedConn || clonedNodeID == "" {
		t.Fatalf("retry canvas ops invalid: patch=%v create=%v conn=%v cloned=%q ops=%+v", sawPatchFailed, sawCreateClone, sawCopiedConn, clonedNodeID, newOps)
	}
	// 原成功成品 ph-2 必须完好保留，绝不被覆盖。
	projNow, _ := canvas.GetProject(ctx, "u1", "p1")
	origOKNode := testFindNode(projNow.Nodes, "ph-2")
	if origOKNode == nil || stringValue(mapFieldAny(origOKNode, "metadata")["storageKey"]) != "sk-batch-2" {
		t.Fatalf("original succeeded node ph-2 was overwritten: %+v", origOKNode)
	}

	// 等待 concurrency=1 提交第 1 条重试（index=1），第 2 条重试（index=2）仍在 pending。
	var retryTask1 string
	waitCondition(t, 2*time.Second, "retry item 1 submitted while item 2 pending", func() bool {
		b, ok, _ := svc.store.GetMediaBatch(ctx, batchID)
		if !ok {
			return false
		}
		its, _ := mediabatch.DecodeItems(b.ItemsJSON)
		if its[1].Status == agentdto.MediaBatchItemSubmitted && its[2].Status == agentdto.MediaBatchItemPending {
			retryTask1 = its[1].TaskID
			return retryTask1 != ""
		}
		return false
	})

	// 6) 用户停止 Agent：仅取消 pending 项（index=2），保留已提交项（index=1）静默回写。
	if _, err := svc.CancelRun(ctx, "u1", "run-batch-1"); err != nil {
		t.Fatalf("CancelRun failed: %v", err)
	}
	waitCondition(t, 2*time.Second, "pending item cancelled and submitted kept", func() bool {
		b, ok, _ := svc.store.GetMediaBatch(ctx, batchID)
		if !ok {
			return false
		}
		its, _ := mediabatch.DecodeItems(b.ItemsJSON)
		return its[2].Status == agentdto.MediaBatchItemCancelled && its[1].Status == agentdto.MediaBatchItemSubmitted
	})

	// 已提交重试项完成后经 NotifyTaskDone 静默回写 ph-1 并落 done，已取消 Run 绝不被唤醒。
	media.setSucceeded(retryTask1, "sk-batch-1-retried")
	svc.NotifyTaskDone(retryTask1)

	waitCondition(t, 2*time.Second, "in-flight retry item finished silently and batch done", func() bool {
		b, ok, _ := svc.store.GetMediaBatch(ctx, batchID)
		if !ok {
			return false
		}
		its, _ := mediabatch.DecodeItems(b.ItemsJSON)
		return b.Phase == agentdto.MediaBatchPhaseDone && its[1].Status == agentdto.MediaBatchItemSucceeded
	})
	finalProj, _ := canvas.GetProject(ctx, "u1", "p1")
	retriedNode := testFindNode(finalProj.Nodes, "ph-1")
	if retriedNode == nil || stringValue(mapFieldAny(retriedNode, "metadata")["storageKey"]) != "sk-batch-1-retried" {
		t.Fatalf("in-flight retry item not written back silently: %+v", retriedNode)
	}
	finalRun, _, _ := svc.store.GetRun(ctx, "run-batch-1")
	if finalRun.Status != agentdto.RunStatusCancelled {
		t.Fatalf("cancelled run must stay cancelled after batch silent completion, got %s", finalRun.Status)
	}
}
