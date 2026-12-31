package application

import (
	"context"
	"encoding/json"
	"errors"
	"mfncanvas/internal/modules/agent/application/prompting"
	"net/http"
	"strings"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/canvascap"
)

func enableAutoPermission(t *testing.T, svc *Service) {
	t.Helper()
	if _, err := svc.SessionAccess(context.Background(), "u1", agentdto.SessionPermission{
		ProjectID: "p1", ConversationID: "c1", Mode: "auto", Version: 0, MaxCreditsMicrocredits: 200_000_000,
	}, true); err != nil {
		t.Fatalf("enable auto permission failed: %v", err)
	}
}

func TestAutoCanvasWriteEmitsUndoReceiptAndTerminalRunUndoPreservesChatAndViewport(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	canvas.mu.Lock()
	canvas.project.Raw["chatSessions"] = []any{map[string]any{"id": "chat-1", "messages": []any{"历史对话"}}}
	canvas.project.Raw["viewport"] = map[string]any{"x": 120.0, "y": 80.0, "k": 1.25}
	canvas.mu.Unlock()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	enableAutoPermission(t, svc)

	ctx := context.Background()
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-auto-1", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"新剧本","content":"第一场戏","sourceNodeIds":[]}`),
	})
	if err != nil {
		t.Fatalf("auto HandleTool failed: %v", err)
	}
	if resp.Details["ok"] != true {
		t.Fatalf("expected ok=true, got %+v", resp.Details)
	}
	if stringValue(resp.Details["approvalId"]) == "" {
		t.Fatalf("finalizeAutoCanvasTool 必须补齐 approvalId: %+v", resp.Details)
	}
	receipt := parseCanvasUndoReceipt(resp.Details["undo"])
	if receipt == nil || receipt.RunID != testRunID || receipt.CanvasID != "p1" || receipt.StepID != "call-auto-1" || !canvascap.IsValidSnapshotHash(receipt.ExpectedSnapshotHash) {
		t.Fatalf("auto 模式未下发合法 undo 回执: %+v", resp.Details["undo"])
	}

	// 验证 RunSnapshot.Projection 能刷新还原 undo 与 undoStatus="applied"。
	snapBefore, err := svc.GetRun(ctx, "u1", testRunID)
	if err != nil || snapBefore.Projection == nil || len(snapBefore.Projection.Tools) != 1 {
		t.Fatalf("GetRun projection unexpected: snap=%+v err=%v", snapBefore, err)
	}
	var projected agentdto.ToolCompletedPayload
	if err := json.Unmarshal(snapBefore.Projection.Tools[0].Payload, &projected); err != nil {
		t.Fatalf("unmarshal projected tool: %v", err)
	}
	if projected.Undo == nil || projected.Undo.ExpectedSnapshotHash != receipt.ExpectedSnapshotHash || projected.UndoStatus != "applied" {
		t.Fatalf("projection undo mismatch: %+v", projected)
	}

	// 将 Run 标记为已终态 completed，并升级会话 PermissionVersion、模拟用户新增聊天记录与平移视口：
	// 验证已终态 Run 仍可撤销、不耦合 PermissionVersion，且撤销后绝不覆盖最新聊天与视口！
	if err := svc.store.DB().WithContext(ctx).Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).
		Update("status", agentdto.RunStatusCompleted).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
		ProjectID: "p1", ConversationID: "c1", Mode: "read_only", Version: 1, MaxCreditsMicrocredits: 0,
	}, true); err != nil {
		t.Fatalf("update permission failed: %v", err)
	}
	canvas.mu.Lock()
	canvas.project.Raw["chatSessions"] = []any{map[string]any{"id": "chat-1", "messages": []any{"历史对话", "撤销前新消息"}}}
	canvas.project.Raw["viewport"] = map[string]any{"x": 999.0, "y": -50.0, "k": 2.0}
	canvas.mu.Unlock()

	undoResp, err := svc.UndoCanvasStep(ctx, "u1", testRunID, agentdto.UndoCanvasStepRequest{
		StepID:               receipt.StepID,
		ExpectedSnapshotHash: receipt.ExpectedSnapshotHash,
		Reason:               "用户撤销此步",
	})
	if err != nil {
		t.Fatalf("UndoCanvasStep failed: %v", err)
	}
	if !undoResp.Accepted || undoResp.CanvasID != "p1" || undoResp.StepID != "call-auto-1" || !canvascap.IsValidSnapshotHash(undoResp.SnapshotHash) {
		t.Fatalf("unexpected undo response: %+v", undoResp)
	}

	// 验证画布节点已回滚，同时聊天记录与最新视口完整保留。
	afterProject, err := canvas.GetProject(ctx, "u1", "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(afterProject.Nodes) != 2 {
		t.Fatalf("期望回滚回原始 2 个节点，实际 %d", len(afterProject.Nodes))
	}
	chatRaw, _ := json.Marshal(afterProject.Raw["chatSessions"])
	if !strings.Contains(string(chatRaw), "撤销前新消息") {
		t.Fatalf("撤销绝不能覆盖最新 chatSessions: %s", string(chatRaw))
	}
	viewportMap, _ := afterProject.Raw["viewport"].(map[string]any)
	if viewportMap["x"] != float64(999) {
		t.Fatalf("撤销绝不能覆盖最新 viewport: %+v", viewportMap)
	}

	// 验证已终态 Run 状态保持 completed 且追加了 canvas_undone 事件。
	events := eventsForRun(t, svc, testRunID)
	foundUndoneEvent := false
	for _, ev := range events {
		if ev.Kind == agentdto.EventCanvasUndone {
			foundUndoneEvent = true
			var payload agentdto.CanvasUndonePayload
			if err := json.Unmarshal([]byte(ev.PayloadJSON), &payload); err != nil {
				t.Fatalf("unmarshal canvas_undone payload: %v", err)
			}
			if payload.CanvasID != "p1" || payload.StepID != "call-auto-1" || payload.SnapshotHash != undoResp.SnapshotHash || payload.Reason != "用户撤销此步" {
				t.Fatalf("canvas_undone payload mismatch: %+v", payload)
			}
		}
	}
	if !foundUndoneEvent {
		t.Fatalf("expected canvas_undone event in run events: %+v", events)
	}
	runAfter, _, _ := svc.store.GetRun(ctx, testRunID)
	if runAfter.Status != agentdto.RunStatusCompleted {
		t.Fatalf("terminal run status must stay completed, got %s", runAfter.Status)
	}

	// 验证刷新投影后 undoStatus="undone"。
	snapAfter, err := svc.GetRun(ctx, "u1", testRunID)
	if err != nil || snapAfter.Projection == nil {
		t.Fatalf("GetRun after undo: %+v %v", snapAfter, err)
	}
	var projectedAfter agentdto.ToolCompletedPayload
	_ = json.Unmarshal(snapAfter.Projection.Tools[0].Payload, &projectedAfter)
	if projectedAfter.UndoStatus != "undone" {
		t.Fatalf("expected projected undoStatus=undone, got %+v", projectedAfter)
	}

	// 幂等重放：画布未再变化时重复撤销同一 step 应幂等成功返回且不重复发事件。
	eventsCountBeforeReplay := len(events)
	replayResp, err := svc.UndoCanvasStep(ctx, "u1", testRunID, agentdto.UndoCanvasStepRequest{
		StepID:               receipt.StepID,
		ExpectedSnapshotHash: receipt.ExpectedSnapshotHash,
	})
	if err != nil || !replayResp.Accepted || replayResp.SnapshotHash != undoResp.SnapshotHash {
		t.Fatalf("idempotent undo replay failed: %+v err=%v", replayResp, err)
	}
	if len(eventsForRun(t, svc, testRunID)) != eventsCountBeforeReplay {
		t.Fatal("idempotent replay must not emit duplicate canvas_undone event")
	}

	// 若画布在撤销后又发生了人工修改，再次重放旧撤销必须返 409 canvas_snapshot_conflict。
	canvas.mu.Lock()
	canvas.project.Title = "撤销后手工改标题"
	canvas.mu.Unlock()
	_, conflictErr := svc.UndoCanvasStep(ctx, "u1", testRunID, agentdto.UndoCanvasStepRequest{
		StepID:               receipt.StepID,
		ExpectedSnapshotHash: receipt.ExpectedSnapshotHash,
	})
	var appErr *kernel.AppError
	if !errors.As(conflictErr, &appErr) || appErr.Status != http.StatusConflict || appErr.Reason != kernel.ReasonCanvasSnapshotConflict {
		t.Fatalf("expected 409 canvas_snapshot_conflict on drifted replay, got %#v", conflictErr)
	}
}

func TestUndoCanvasStepRejectsConflictNonLatestNotUndoableAndLegacyDecideUndo(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	enableAutoPermission(t, svc)
	ctx := context.Background()

	// 第一步与第二步连续写入。
	r1, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "step-1", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"步骤1","content":"内容1","sourceNodeIds":[]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec1 := parseCanvasUndoReceipt(r1.Details["undo"])
	r2, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "step-2", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"步骤2","content":"内容2","sourceNodeIds":[]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec2 := parseCanvasUndoReceipt(r2.Details["undo"])
	if rec1 == nil || rec2 == nil {
		t.Fatalf("missing undo receipts: r1=%+v r2=%+v", r1.Details, r2.Details)
	}

	// 非法哈希格式 400。
	var appErr *kernel.AppError
	if _, err := svc.UndoCanvasStep(ctx, "u1", testRunID, agentdto.UndoCanvasStepRequest{StepID: "step-2", ExpectedSnapshotHash: "bad-hash"}); !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest {
		t.Fatalf("invalid hash expected 400, got %#v", err)
	}

	// 非最新一步 step-1 必须返 409 conflict。
	if _, err := svc.UndoCanvasStep(ctx, "u1", testRunID, agentdto.UndoCanvasStepRequest{StepID: rec1.StepID, ExpectedSnapshotHash: rec1.ExpectedSnapshotHash}); !errors.As(err, &appErr) || appErr.Status != http.StatusConflict || appErr.Reason != kernel.ReasonConflict {
		t.Fatalf("non-latest step expected 409 conflict, got %#v", err)
	}

	// 活跃 Run 运行期间撤销 step-2 必须被活跃 Agent 守卫拦截并返回 409 canvas_agent_busy。
	if _, err := svc.UndoCanvasStep(ctx, "u1", testRunID, agentdto.UndoCanvasStepRequest{StepID: rec2.StepID, ExpectedSnapshotHash: rec2.ExpectedSnapshotHash}); !errors.As(err, &appErr) || appErr.Status != http.StatusConflict || appErr.Reason != kernel.ReasonCanvasAgentBusy {
		t.Fatalf("active run undo expected 409 canvas_agent_busy, got %#v", err)
	}

	// Run 结束后，人工手工编辑画布再撤销 step-2 必须返 409 canvas_snapshot_conflict 且不覆盖手工修改。
	if err := svc.store.DB().WithContext(ctx).Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).
		Update("status", agentdto.RunStatusCompleted).Error; err != nil {
		t.Fatal(err)
	}
	canvas.mu.Lock()
	canvas.project.Nodes[0]["title"] = "用户手工改了源节点"
	canvas.mu.Unlock()
	if _, err := svc.UndoCanvasStep(ctx, "u1", testRunID, agentdto.UndoCanvasStepRequest{StepID: rec2.StepID, ExpectedSnapshotHash: rec2.ExpectedSnapshotHash}); !errors.As(err, &appErr) || appErr.Status != http.StatusConflict || appErr.Reason != kernel.ReasonCanvasSnapshotConflict {
		t.Fatalf("manual edit conflict expected 409 canvas_snapshot_conflict, got %#v", err)
	}
	if p, _ := canvas.GetProject(ctx, "u1", "p1"); p.Nodes[0]["title"] != "用户手工改了源节点" {
		t.Fatal("冲突撤销绝不能覆盖用户手工修改")
	}

	// 模拟 >1MiB BeforeSemanticOmitted：标 not_undoable、不下发 undo 回执且撤销返 409 conflict。
	if err := svc.store.DB().WithContext(ctx).Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).
		Update("status", agentdto.RunStatusRunning).Error; err != nil {
		t.Fatal(err)
	}
	canvas.mu.Lock()
	canvas.beforeSemanticOmitted = true
	canvas.mu.Unlock()
	r3, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "step-3-huge", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"超大画布步骤","content":"内容3","sourceNodeIds":[]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if r3.Details["undo"] != nil {
		t.Fatalf("BeforeSemanticOmitted 不应下发 undo 回执: %+v", r3.Details["undo"])
	}
	if err := svc.store.DB().WithContext(ctx).Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).
		Update("status", agentdto.RunStatusCompleted).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UndoCanvasStep(ctx, "u1", testRunID, agentdto.UndoCanvasStepRequest{StepID: "step-3-huge", ExpectedSnapshotHash: strings.Repeat("a", 64)}); !errors.As(err, &appErr) || appErr.Status != http.StatusConflict || appErr.Reason != kernel.ReasonConflict {
		t.Fatalf("not_undoable expected 409 conflict, got %#v", err)
	}

	// 旧双轨 DecideAction decision="undo" 必须返回 400 invalid_argument。
	_, legacyErr := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: "ap-1", ProjectID: "p1", ConversationID: "c1", Version: 1, Digest: "d", Key: "k-undo", Decision: "undo",
	})
	if !errors.As(legacyErr, &appErr) || appErr.Status != http.StatusBadRequest || appErr.Reason != kernel.ReasonInvalidArgument {
		t.Fatalf("legacy decision=undo must return 400 invalid_argument, got %#v", legacyErr)
	}
}

func TestAgentToolsEnforceCanvasCapConnectionsCardNodesAndPromptSummary(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	canvas.mu.Lock()
	canvas.project.Nodes = append(canvas.project.Nodes,
		map[string]any{"id": "grp1", "type": "group", "title": "分组", "position": map[string]any{"x": 0, "y": 0}, "width": 760.0, "height": 480.0, "metadata": map[string]any{}},
		map[string]any{"id": "dir1", "type": "director", "title": "导演台", "position": map[string]any{"x": 0, "y": 0}, "width": 360.0, "height": 320.0, "metadata": map[string]any{}},
		map[string]any{"id": "aud1", "type": "audio", "title": "音频", "position": map[string]any{"x": 0, "y": 0}, "width": 340.0, "height": 160.0, "metadata": map[string]any{}},
		map[string]any{"id": "char1", "type": "character", "title": "角色卡", "position": map[string]any{"x": 0, "y": 0}, "width": 280.0, "height": 360.0, "metadata": map[string]any{"characterCard": map[string]any{"name": "林晓", "role": "女主", "outfits": []any{}}}},
		map[string]any{"id": "prod1", "type": "product", "title": "商品卡", "position": map[string]any{"x": 0, "y": 0}, "width": 280.0, "height": 360.0, "metadata": map[string]any{"productCard": map[string]any{"name": "星云杯", "sellingPoints": []any{}, "activeImageIds": []any{}, "images": []any{}}}},
	)
	canvas.mu.Unlock()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	enableAutoPermission(t, svc)
	ctx := context.Background()

	// 1. group 禁连、director 禁连 text、audio 禁连 text、任意节点禁连入 character/product、product 禁连 audio。
	for _, tc := range []struct {
		callID string
		from   string
		to     string
	}{
		{"conn-group", "grp1", "n1"},
		{"conn-dir-text", "dir1", "n1"},
		{"conn-audio-text", "aud1", "n1"},
		{"conn-to-char", "n1", "char1"},
		{"conn-to-prod", "n1", "prod1"},
		{"conn-prod-audio", "prod1", "aud1"},
	} {
		resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: tc.callID, Name: "create_connection",
			Arguments: json.RawMessage(`{"fromNodeId":"` + tc.from + `","toNodeId":"` + tc.to + `"}`),
		})
		if err != nil {
			t.Fatalf("%s error: %v", tc.callID, err)
		}
		if resp.Details["ok"] == true || resp.Details["code"] != "invalid_connection" {
			t.Fatalf("%s should be rejected as invalid_connection, got %+v", tc.callID, resp.Details)
		}
	}
	// character -> director / audio、product -> director 允许连接。
	for _, tc := range []struct {
		callID string
		from   string
		to     string
	}{
		{"conn-char-dir", "char1", "dir1"},
		{"conn-char-aud", "char1", "aud1"},
		{"conn-prod-dir", "prod1", "dir1"},
	} {
		resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: tc.callID, Name: "create_connection",
			Arguments: json.RawMessage(`{"fromNodeId":"` + tc.from + `","toNodeId":"` + tc.to + `"}`),
		})
		if err != nil || resp.Details["ok"] != true {
			t.Fatalf("%s should succeed, got resp=%+v err=%v", tc.callID, resp.Details, err)
		}
	}

	// 2. 独立 character 与 product 节点禁止通过 update_text_node 改写正文，但允许通过 patch_node 改标题与坐标，并支持按 type 查询。
	for _, tc := range []struct {
		callID   string
		nodeID   string
		nodeType string
		newTitle string
	}{
		{"char", "char1", "character", "主角-林晓"},
		{"prod", "prod1", "product", "主推-星云杯"},
	} {
		respContent, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: tc.callID + "-rewrite", Name: "update_text_node",
			Arguments: json.RawMessage(`{"nodeId":"` + tc.nodeID + `","content":"试图覆盖卡片正文"}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		if respContent.Details["ok"] == true || respContent.Details["code"] != "invalid_node_type" {
			t.Fatalf("%s content rewrite must be rejected as invalid_node_type, got %+v", tc.nodeType, respContent.Details)
		}
		respTitle, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: tc.callID + "-title", Name: "update_node",
			Arguments: json.RawMessage(`{"nodeId":"` + tc.nodeID + `","title":"` + tc.newTitle + `"}`),
		})
		if err != nil || respTitle.Details["ok"] != true {
			t.Fatalf("%s title update should succeed: resp=%+v err=%v", tc.nodeType, respTitle.Details, err)
		}
		respQuery, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: tc.callID + "-query", Name: "query_canvas_nodes",
			Arguments: json.RawMessage(`{"type":"` + tc.nodeType + `"}`),
		})
		if err != nil || respQuery.Details["ok"] != true {
			t.Fatalf("query_canvas_nodes type=%s failed: resp=%+v err=%v", tc.nodeType, respQuery.Details, err)
		}
		rawItems, err := json.Marshal(respQuery.Details["items"])
		if err != nil {
			t.Fatalf("marshal query_canvas_nodes items failed: %v", err)
		}
		var items []map[string]any
		if err := json.Unmarshal(rawItems, &items); err != nil || len(items) != 1 || items[0]["id"] != tc.nodeID {
			t.Fatalf("query_canvas_nodes type=%s unexpected items: %#v", tc.nodeType, respQuery.Details["items"])
		}
	}
	// arrange_nodes 底层走 patch_node 修改 position.x / position.y，验证 character 与 product 节点均可正常调坐标。
	respArrange, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "cards-arrange", Name: "arrange_nodes",
		Arguments: json.RawMessage(`{"nodeIds":["char1","prod1"],"mode":"grid"}`),
	})
	if err != nil || respArrange.Details["ok"] != true {
		t.Fatalf("arrange_nodes for character/product failed: resp=%+v err=%v", respArrange.Details, err)
	}

	// 3. systemPromptSections 注入 canvascap.BuiltinRegistry().PromptSummary()（含版本与指纹）。
	run, _, _ := svc.store.GetRun(ctx, testRunID)
	proj, _ := canvas.GetProject(ctx, "u1", "p1")
	sections := svc.buildSystemPromptSections(ctx, run, &runState{Prompt: "继续"}, proj)
	fullPrompt := prompting.JoinPromptSections(sections)
	if !strings.Contains(fullPrompt, canvascap.SetVersion) || !strings.Contains(fullPrompt, canvascap.BuiltinRegistry().Hash()) {
		t.Fatalf("system prompt 缺少 canvascap 能力摘要版本或指纹: hash=%s", canvascap.BuiltinRegistry().Hash())
	}

	// 4. DeleteConversation 级联清理 agent_canvas_mutations。
	if err := svc.store.DB().WithContext(ctx).Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).
		Update("status", agentdto.RunStatusCompleted).Error; err != nil {
		t.Fatal(err)
	}
	var beforeCount int64
	svc.store.DB().WithContext(ctx).Model(&agentmodel.AgentCanvasMutation{}).Where("run_id = ?", testRunID).Count(&beforeCount)
	if beforeCount == 0 {
		t.Fatal("expected persisted agent_canvas_mutations before delete")
	}
	if _, err := svc.DeleteConversation(ctx, "u1", "p1", "c1"); err != nil {
		t.Fatalf("DeleteConversation failed: %v", err)
	}
	var afterCount int64
	svc.store.DB().WithContext(ctx).Model(&agentmodel.AgentCanvasMutation{}).Where("run_id = ?", testRunID).Count(&afterCount)
	if afterCount != 0 {
		t.Fatalf("DeleteConversation must cascade delete agent_canvas_mutations, remaining=%d", afterCount)
	}
}
