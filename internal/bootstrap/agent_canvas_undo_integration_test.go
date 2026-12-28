package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/canvas/document"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepo "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/canvascap"
)

// TestAgentCanvasStepUndoEndToEndWithRealCanvasService 用真实 PostgreSQL + CanvasDocumentService + CanvasAdapter + Agent Service 验证：
// 1. 审批模式写画布落库 agent_canvas_mutations 并生成准确 undo 回执；
// 2. 随后更新画布 chatSessions/viewport 非语义字段，已终态 Run 调用 UndoCanvasStep 成功回滚节点并完整保留聊天与视口；
// 3. 人工修改画布语义节点后再尝试撤销，必返 409 canvas_snapshot_conflict 且不覆盖人工修改。
func TestAgentCanvasStepUndoEndToEndWithRealCanvasService(t *testing.T) {
	f := newBillingChainFixture(t)
	t.Cleanup(func() { f.agent.Close(time.Second) })
	ctx := canvasTestContext(f.userID)
	now := time.Now().UTC()
	expires := now.Add(time.Minute)

	// 写入初始聊天记录与视口（set_field 严格校验 beforeValue 基线）。
	initChats := json.RawMessage(`[{"id":"chat-init","title":"初始会话"}]`)
	initViewport := json.RawMessage(`{"x":10,"y":20,"zoom":1}`)
	if _, err := f.projects.ApplyCanvasOperations(ctx, f.canvasID, canvassvc.CanvasOperationsRequest{
		MutationID:   "seed-chat-viewport",
		BaseRevision: 1,
		Operations: []document.Operation{
			{Type: "set_field", Field: "chatSessions", Value: initChats, BeforeValue: json.RawMessage(`null`)},
			{Type: "set_field", Field: "viewport", Value: initViewport, BeforeValue: json.RawMessage(`null`)},
		},
	}); err != nil {
		t.Fatalf("seed chat/viewport failed: %v", err)
	}

	// 插入一条活跃 API Run 并走审批模式写画布。
	runID := "run-e2e-undo"
	run := &agentmodel.AgentRun{
		ID: runID, UserID: f.userID, ProjectID: f.canvasID, ConversationID: "conv-e2e-undo",
		Status: agentdto.RunStatusRunning, IdempotencyKey: "idem-e2e-undo", RequestHash: "h1",
		ModelSelectionJSON: `{}`, ThinkingLevel: "low", AgentTurnID: "turn-e2e-undo",
		MaxCredits: 100, MaxSteps: 10, StateJSON: `{"prompt":"创建文本"}`,
		Revision: 1, LeaseOwner: "owner-e2e", LeaseEpoch: 1, LeaseExpiresAt: &expires,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := f.store.WithContext(ctx).Create(run).Error; err != nil {
		t.Fatalf("create run failed: %v", err)
	}
	fence := agentdto.RunLeaseFence{RunID: runID, LeaseOwner: "owner-e2e", LeaseEpoch: 1}
	resp, err := f.agent.HandleTool(ctx, fence, agentdto.BridgeToolRequest{
		ProtocolVersion: agentdto.BridgeProtocolVersion, RunID: runID, CallID: "call-e2e-1", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"分镜脚本","content":"第一幕开场","sourceNodeIds":[]}`),
	})
	if err != nil || resp.Details["code"] != "waiting_approval" {
		t.Fatalf("stage approval failed: resp=%+v err=%v", resp, err)
	}
	cards, err := f.agent.ListActions(ctx, f.userID, f.canvasID, "conv-e2e-undo")
	if err != nil || len(cards) != 1 {
		t.Fatalf("list actions failed: cards=%+v err=%v", cards, err)
	}
	approved, err := f.agent.DecideAction(ctx, f.userID, agentdto.ActionDecision{
		ApprovalID: cards[0].Approval.ID, ProjectID: f.canvasID, ConversationID: "conv-e2e-undo",
		Version: cards[0].Intent.Version, Digest: cards[0].Intent.Digest, Key: "approve-e2e-1", Decision: "approved",
	})
	if err != nil || approved.Attempt.State != "completed" {
		t.Fatalf("approve action failed: card=%+v err=%v", approved, err)
	}

	// 验证 Run 投影返回有效 undo 回执。
	runSnap, err := f.agent.GetRun(ctx, f.userID, runID)
	if err != nil || runSnap.Projection == nil || len(runSnap.Projection.Tools) == 0 {
		t.Fatalf("get run projection failed: snap=%+v err=%v", runSnap, err)
	}
	var toolPayload agentdto.ToolCompletedPayload
	if err := json.Unmarshal(runSnap.Projection.Tools[0].Payload, &toolPayload); err != nil {
		t.Fatalf("unmarshal tool payload: %v", err)
	}
	if toolPayload.Undo == nil || !canvascap.IsValidSnapshotHash(toolPayload.Undo.ExpectedSnapshotHash) || toolPayload.UndoStatus != "applied" {
		t.Fatalf("expected valid undo receipt in projection, got %+v", toolPayload)
	}

	// 将 Run 标记为已完成且已释放租约与等待回调（模拟真实 Pi Runner 领走审批结果并 FinishRun 终态），
	// 同时在画布追加新聊天消息与视口平移（非语义变更）。
	if err := f.store.WithContext(ctx).Model(&agentmodel.WaitingCall{}).Where("run_id = ?", runID).Update("status", "completed").Error; err != nil {
		t.Fatal(err)
	}
	if err := f.store.WithContext(ctx).Model(&agentmodel.AgentRun{}).Where("id = ?", runID).Updates(map[string]any{
		"status":           agentdto.RunStatusCompleted,
		"lease_owner":      "",
		"lease_expires_at": nil,
	}).Error; err != nil {
		t.Fatal(err)
	}
	rawBeforeUndo, metaBeforeUndo, err := f.projects.CurrentUserCanvasProject(ctx, f.canvasID)
	if err != nil {
		t.Fatalf("load project before chat update: %v", err)
	}
	if !strings.Contains(string(rawBeforeUndo), "第一幕开场") {
		t.Fatalf("expected newly created text node in canvas: %s", string(rawBeforeUndo))
	}
	if _, err := f.projects.ApplyCanvasOperations(ctx, f.canvasID, canvassvc.CanvasOperationsRequest{
		MutationID:   "update-chat-viewport-before-undo",
		BaseRevision: metaBeforeUndo.Revision,
		Operations: []document.Operation{
			{Type: "set_field", Field: "chatSessions", Value: json.RawMessage(`[{"id":"chat-init","title":"初始会话"},{"id":"chat-latest","title":"撤销前最新对话"}]`), BeforeValue: initChats},
			{Type: "set_field", Field: "viewport", Value: json.RawMessage(`{"x":555,"y":666,"zoom":1.5}`), BeforeValue: initViewport},
		},
	}); err != nil {
		t.Fatalf("update chat/viewport before undo failed: %v", err)
	}

	// 执行单步 CAS 撤销（穿透真实 CanvasAdapter -> CanvasDocumentService.UndoCanvasSemanticSnapshot -> WithQuota 锁序）。
	undoResp, err := f.agent.UndoCanvasStep(ctx, f.userID, runID, agentdto.UndoCanvasStepRequest{
		StepID:               toolPayload.Undo.StepID,
		ExpectedSnapshotHash: toolPayload.Undo.ExpectedSnapshotHash,
		Reason:               "e2e 撤销",
	})
	if err != nil {
		t.Fatalf("UndoCanvasStep e2e failed: %v", err)
	}
	if !undoResp.Accepted || undoResp.CanvasID != f.canvasID || undoResp.StepID != "call-e2e-1" {
		t.Fatalf("unexpected undoResp: %+v", undoResp)
	}

	// 验证真实画布：新增脚本节点已被撤销，同时最新聊天记录和视口 100% 保留。
	rawAfterUndo, metaAfterUndo, err := f.projects.CurrentUserCanvasProject(ctx, f.canvasID)
	if err != nil {
		t.Fatalf("load project after undo: %v", err)
	}
	if strings.Contains(string(rawAfterUndo), "第一幕开场") {
		t.Fatalf("created text node should be removed after undo: %s", string(rawAfterUndo))
	}
	if !strings.Contains(string(rawAfterUndo), "撤销前最新对话") || !strings.Contains(string(rawAfterUndo), `"x":555`) {
		t.Fatalf("undo must preserve latest chatSessions and viewport: %s", string(rawAfterUndo))
	}

	// 验证重复撤销幂等，且后续手工修改画布后再重放旧撤销返回真实 409 canvas_snapshot_conflict。
	if _, err := f.agent.UndoCanvasStep(ctx, f.userID, runID, agentdto.UndoCanvasStepRequest{
		StepID:               toolPayload.Undo.StepID,
		ExpectedSnapshotHash: toolPayload.Undo.ExpectedSnapshotHash,
	}); err != nil {
		t.Fatalf("idempotent replay failed: %v", err)
	}
	if _, err := f.projects.ApplyCanvasOperations(ctx, f.canvasID, canvassvc.CanvasOperationsRequest{
		MutationID:   "manual-rename-after-undo",
		BaseRevision: metaAfterUndo.Revision,
		Operations:   []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"人工修改后标题"`), BeforeValue: json.RawMessage(`"计费画布"`)}},
	}); err != nil {
		t.Fatalf("manual edit failed: %v", err)
	}
	_, conflictErr := f.agent.UndoCanvasStep(context.Background(), f.userID, runID, agentdto.UndoCanvasStepRequest{
		StepID:               toolPayload.Undo.StepID,
		ExpectedSnapshotHash: toolPayload.Undo.ExpectedSnapshotHash,
	})
	var appErr *kernel.AppError
	if !errors.As(conflictErr, &appErr) || appErr.Status != http.StatusConflict || appErr.Reason != canvassvc.ReasonCanvasSnapshotConflict {
		t.Fatalf("expected 409 canvas_snapshot_conflict, got %#v", conflictErr)
	}
}

// TestAgentCanvasStepUndoEndToEndCleanedHashReplayAndAtomicBusyGuard 验证 P0-2 彻底根治：
// 1. 撤销前像包含在途 taskId/loading 与随后被强删的断链媒体（落库清洗后 finalHash != BeforeSnapshotHash）；
// 2. 活跃 Agent Run 存在时在真实画布写锁事务内原子返回 409 canvas_agent_busy；
// 3. 首次撤销成功持久化 undone_snapshot_hash == finalHash；
// 4. 超时重放该撤销请求 100% 幂等成功并返回 finalHash；
// 5. 随后手工修改画布再重放必返 409 canvas_snapshot_conflict。
func TestAgentCanvasStepUndoEndToEndCleanedHashReplayAndAtomicBusyGuard(t *testing.T) {
	f := newBillingChainFixture(t)
	t.Cleanup(func() { f.agent.Close(time.Second) })
	ctx := canvasTestContext(f.userID)
	now := time.Now().UTC()
	expires := now.Add(time.Minute)

	// 准备一个媒体资源与对应素材库记录并放入画布（附带运行态 taskId / status=loading，模拟在途节点）。
	const purgedResID = "res-e2e-undo-purged"
	const purgedAssetID = "asset-e2e-undo-purged"
	if err := storagerepo.NewStore(f.store).CreateResource(&storagedto.Resource{
		ID: purgedResID, UserID: f.userID, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "e2e/undo-purged.png", MimeType: "image/png", Size: 16,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("seed resource: %v", err)
	}
	nowStr := now.Format(time.RFC3339Nano)
	if err := f.store.WithContext(ctx).Exec(
		`INSERT INTO assets (id, user_id, kind, title, status, payload, created_at, updated_at) VALUES (?, ?, 'image', '在途断链图', 'active', ?, ?, ?)`,
		purgedAssetID, f.userID, `{"id":"`+purgedAssetID+`","data":{"storageKey":"resource:`+purgedResID+`"}}`, nowStr, nowStr,
	).Error; err != nil {
		t.Fatalf("seed asset: %v", err)
	}
	imgNode, _ := json.Marshal(map[string]any{
		"id": "n-e2e-dirty", "type": "image", "title": "在途断链图",
		"position": map[string]any{"x": 100, "y": 100},
		"metadata": map[string]any{
			"assetId":    purgedAssetID,
			"storageKey": "resource:" + purgedResID,
			"content":    "/api/resources/" + purgedResID + "/file",
			"status":     "loading",
			"taskId":     "task-inflight-e2e",
			"taskStatus": "running",
		},
	})
	seedRes, err := f.projects.ApplyCanvasOperations(ctx, f.canvasID, canvassvc.CanvasOperationsRequest{
		MutationID:   "seed-dirty-media",
		BaseRevision: 1,
		Operations:   []document.Operation{{Type: "create_node", Node: imgNode}},
	})
	if err != nil {
		t.Fatalf("seed dirty media node failed: %v", err)
	}

	// 启动活跃 Run 并由 Agent 执行 create_text_node（自动留存含 taskId 与 purgedResID 的前像）。
	runID := "run-e2e-undo-cleaned"
	run := &agentmodel.AgentRun{
		ID: runID, UserID: f.userID, ProjectID: f.canvasID, ConversationID: "conv-e2e-undo-cleaned",
		Status: agentdto.RunStatusRunning, IdempotencyKey: "idem-e2e-undo-cleaned", RequestHash: "h2",
		ModelSelectionJSON: `{}`, ThinkingLevel: "low", AgentTurnID: "turn-e2e-undo-cleaned",
		MaxCredits: 100, MaxSteps: 10, StateJSON: `{"prompt":"加备注"}`,
		Revision: 1, LeaseOwner: "owner-e2e-2", LeaseEpoch: 1, LeaseExpiresAt: &expires,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := f.store.WithContext(ctx).Create(run).Error; err != nil {
		t.Fatalf("create run failed: %v", err)
	}
	if _, err := f.agent.SessionAccess(ctx, f.userID, agentdto.SessionPermission{
		ProjectID: f.canvasID, ConversationID: "conv-e2e-undo-cleaned", Mode: "auto", Version: 0, MaxCreditsMicrocredits: 200_000_000,
	}, true); err != nil {
		t.Fatalf("enable auto mode failed: %v", err)
	}
	fence := agentdto.RunLeaseFence{RunID: runID, LeaseOwner: "owner-e2e-2", LeaseEpoch: 1}
	resp, err := f.agent.HandleTool(ctx, fence, agentdto.BridgeToolRequest{
		ProtocolVersion: agentdto.BridgeProtocolVersion, RunID: runID, CallID: "call-e2e-cleaned-1", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"临时备注","content":"待撤销备注","sourceNodeIds":[]}`),
	})
	if err != nil || resp.Details["ok"] != true {
		t.Fatalf("auto create_text_node failed: resp=%+v err=%v", resp, err)
	}
	runSnap, err := f.agent.GetRun(ctx, f.userID, runID)
	if err != nil || runSnap.Projection == nil || len(runSnap.Projection.Tools) == 0 {
		t.Fatalf("get run projection failed: snap=%+v err=%v", runSnap, err)
	}
	var toolPayload agentdto.ToolCompletedPayload
	if err := json.Unmarshal(runSnap.Projection.Tools[0].Payload, &toolPayload); err != nil || toolPayload.Undo == nil {
		t.Fatalf("unexpected tool payload: %+v err=%v", toolPayload, err)
	}

	// 1. Run 仍处于活跃态时调用撤销：必须由真实事务内 checkBusyTx 原子返回 409 canvas_agent_busy。
	var appErr *kernel.AppError
	if _, busyErr := f.agent.UndoCanvasStep(ctx, f.userID, runID, agentdto.UndoCanvasStepRequest{
		StepID:               toolPayload.Undo.StepID,
		ExpectedSnapshotHash: toolPayload.Undo.ExpectedSnapshotHash,
	}); !errors.As(busyErr, &appErr) || appErr.Status != http.StatusConflict || appErr.Reason != kernel.ReasonCanvasAgentBusy {
		t.Fatalf("expected 409 canvas_agent_busy while run active, got %#v", busyErr)
	}

	// 结束 Run 并在撤销前强删该资源，令撤销落库时同时发生运行态清洗与断链剥离（finalHash != BeforeSnapshotHash）。
	if err := f.store.WithContext(ctx).Model(&agentmodel.AgentRun{}).Where("id = ?", runID).Updates(map[string]any{
		"status":           agentdto.RunStatusCompleted,
		"lease_owner":      "",
		"lease_expires_at": nil,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.store.WithContext(ctx).Exec(`DELETE FROM assets WHERE id = ?`, purgedAssetID).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.store.WithContext(ctx).Exec(`DELETE FROM resources WHERE id = ?`, purgedResID).Error; err != nil {
		t.Fatal(err)
	}

	var mutBefore agentmodel.AgentCanvasMutation
	if err := f.store.WithContext(ctx).Where("run_id = ?", runID).First(&mutBefore).Error; err != nil {
		t.Fatal(err)
	}

	// 2. 首次撤销成功且落库 finalHash 必然不同于未清洗前的 BeforeSnapshotHash。
	firstResp, err := f.agent.UndoCanvasStep(ctx, f.userID, runID, agentdto.UndoCanvasStepRequest{
		StepID:               toolPayload.Undo.StepID,
		ExpectedSnapshotHash: toolPayload.Undo.ExpectedSnapshotHash,
		Reason:               "验证清洗后哈希重放",
	})
	if err != nil {
		t.Fatalf("first UndoCanvasStep failed: %v", err)
	}
	if !firstResp.Accepted || firstResp.Revision <= seedRes.Revision {
		t.Fatalf("unexpected firstResp: %+v", firstResp)
	}
	if firstResp.SnapshotHash == mutBefore.BeforeSnapshotHash {
		t.Fatalf("expected cleaned finalHash != BeforeSnapshotHash (%s)", mutBefore.BeforeSnapshotHash)
	}
	var mutAfter agentmodel.AgentCanvasMutation
	if err := f.store.WithContext(ctx).Where("id = ?", mutBefore.ID).First(&mutAfter).Error; err != nil {
		t.Fatal(err)
	}
	if mutAfter.UndoneSnapshotHash != firstResp.SnapshotHash {
		t.Fatalf("persisted undone_snapshot_hash = %q, want %q", mutAfter.UndoneSnapshotHash, firstResp.SnapshotHash)
	}

	// 3. 超时重放同一撤销请求：必须 100% 幂等成功且返回一致的 finalHash。
	replayResp, err := f.agent.UndoCanvasStep(ctx, f.userID, runID, agentdto.UndoCanvasStepRequest{
		StepID:               toolPayload.Undo.StepID,
		ExpectedSnapshotHash: toolPayload.Undo.ExpectedSnapshotHash,
	})
	if err != nil {
		t.Fatalf("idempotent replay after cleaned undo failed: %v", err)
	}
	if !replayResp.Accepted || replayResp.SnapshotHash != firstResp.SnapshotHash || replayResp.Revision != firstResp.Revision {
		t.Fatalf("replayResp mismatch: got=%+v wantHash=%s wantRev=%d", replayResp, firstResp.SnapshotHash, firstResp.Revision)
	}

	// 4. 手工修改画布后再次重放：必返 409 canvas_snapshot_conflict。
	if _, err := f.projects.ApplyCanvasOperations(ctx, f.canvasID, canvassvc.CanvasOperationsRequest{
		MutationID:   "manual-edit-after-cleaned-undo",
		BaseRevision: firstResp.Revision,
		Operations:   []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"清洗撤销后再编辑"`), BeforeValue: json.RawMessage(`"计费画布"`)}},
	}); err != nil {
		t.Fatalf("manual edit after cleaned undo failed: %v", err)
	}
	_, driftErr := f.agent.UndoCanvasStep(ctx, f.userID, runID, agentdto.UndoCanvasStepRequest{
		StepID:               toolPayload.Undo.StepID,
		ExpectedSnapshotHash: toolPayload.Undo.ExpectedSnapshotHash,
	})
	if !errors.As(driftErr, &appErr) || appErr.Status != http.StatusConflict || appErr.Reason != canvassvc.ReasonCanvasSnapshotConflict {
		t.Fatalf("expected 409 canvas_snapshot_conflict after manual edit, got %#v", driftErr)
	}
}
