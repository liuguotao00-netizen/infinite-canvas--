package application

import (
	"context"
	"encoding/json"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"sync"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentservice "mfncanvas/internal/modules/agent/service"
)

func decodeProjectionPayload(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("投影载荷不是 JSON 对象: %s err=%v", string(raw), err)
	}
	return payload
}

func TestRunSnapshotProjectionVersionWatermarkAndTerminalTransition(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "proj-call", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"投影草稿","content":"正文","sourceNodeIds":[]}`),
	})
	if err != nil || resp.Details["code"] != "waiting_approval" {
		t.Fatalf("stage failed: %+v err=%v", resp, err)
	}
	snapshot, err := svc.GetRun(ctx, "u1", testRunID)
	if err != nil || snapshot.Projection == nil {
		t.Fatalf("snapshot missing projection: %+v err=%v", snapshot, err)
	}
	proj := snapshot.Projection
	if proj.Version != agentdto.SnapshotProjectionVersion || proj.EventWatermark != snapshot.LatestEventSeq {
		t.Fatalf("投影版本或水位不匹配: %+v latest=%d", proj, snapshot.LatestEventSeq)
	}
	if len(proj.Tools) != 1 || proj.Tools[0].Kind != agentdto.EventToolPending {
		t.Fatalf("等待工具投影错误: %+v", proj.Tools)
	}
	pending := decodeProjectionPayload(t, proj.Tools[0].Payload)
	if pending["callId"] != "proj-call" || pending["code"] != agentdto.ToolPendingWaitingApproval || pending["approvalId"] == "" || pending["waitingCallId"] == "" || pending["kind"] != "approval" {
		t.Fatalf("pending 投影字段缺失: %+v", pending)
	}
	if proj.WaitingCall == nil || proj.WaitingCall.Status != agentdto.WaitingCallStatusWaiting || proj.WaitingCall.FormID != pending["approvalId"] {
		t.Fatalf("等待指针投影错误: %+v", proj.WaitingCall)
	}
	// JSON 契约字段名必须与前端严格解析一致。
	rawSnapshot, _ := json.Marshal(snapshot)
	var decoded map[string]any
	_ = json.Unmarshal(rawSnapshot, &decoded)
	rawProj := decoded["projection"].(map[string]any)
	for _, key := range []string{"version", "eventWatermark", "tools", "waitingCall", "contextUsage"} {
		if _, ok := rawProj[key]; !ok {
			t.Fatalf("projection 缺少键 %s: %s", key, rawSnapshot)
		}
	}
	if _, ok := rawProj["contextUsage"].([]any); !ok {
		t.Fatalf("projection.contextUsage 必须是数组（无记录时为空列表）: %s", rawSnapshot)
	}
	toolEntry := rawProj["tools"].([]any)[0].(map[string]any)
	if len(toolEntry) != 2 || toolEntry["kind"] == nil || toolEntry["payload"] == nil {
		t.Fatalf("投影工具项只能包含 kind/payload: %v", toolEntry)
	}
	waitingObj := rawProj["waitingCall"].(map[string]any)
	for key := range waitingObj {
		switch key {
		case "waitingCallId", "runtime", "kind", "callId", "tool", "formId", "formVersion", "status":
		default:
			t.Fatalf("waitingCall 未知字段 %s", key)
		}
	}

	svc.closed.Store(true)
	approveStage(t, svc, "canvas")
	snapshot, err = svc.GetRun(ctx, "u1", testRunID)
	if err != nil || snapshot.Projection == nil || snapshot.Projection.EventWatermark != snapshot.LatestEventSeq {
		t.Fatalf("终态后快照投影错误: %+v err=%v", snapshot, err)
	}
	if len(snapshot.Projection.Tools) != 1 || snapshot.Projection.Tools[0].Kind != agentdto.EventToolCompleted {
		t.Fatalf("工具终态投影错误: %+v", snapshot.Projection.Tools)
	}
	completed := decodeProjectionPayload(t, snapshot.Projection.Tools[0].Payload)
	if completed["outcome"] == "" || completed["result"] == nil || completed["nodeId"] == "" {
		t.Fatalf("completed 投影字段缺失: %+v", completed)
	}
	if _, ok := completed["outcome"].(string); !ok {
		t.Fatalf("outcome 类型错误: %+v", completed)
	}
	// 所有持久事件只能是白名单终态 kind。
	for _, event := range eventsForRun(t, svc, testRunID) {
		if event.Kind == "waiting_approval" || event.Kind == "unknown" {
			t.Fatalf("出现旧事件或未知事件: %s", event.Kind)
		}
		if event.Kind == agentdto.EventToolCompleted && !strings.Contains(event.PayloadJSON, `"outcome"`) {
			t.Fatalf("tool_completed 必须携带 outcome: %s", event.PayloadJSON)
		}
	}
}

func TestDeliveryFactsFromResultCoversPartialMaterializationWritebackAndBilling(t *testing.T) {
	partial := map[string]any{
		"ok": true, "nodeId": "n3", "taskId": "task-1", "submitted": true, "status": "success", "revision": float64(5),
		"materialization": map[string]any{"expected": float64(2), "materialized": float64(1), "failedOutputIndexes": []any{float64(1)}},
		"writeback":       map[string]any{"state": "failed", "nodeId": "n3", "taskId": "task-1"},
		"billing":         map[string]any{"status": "pending_review"},
	}
	facts := deliveryFactsFromResult(partial)
	if facts == nil {
		t.Fatal("交付事实为空")
	}
	mat, ok := facts["materialization"].(map[string]any)
	if !ok || mat["expected"] != int64(2) || mat["materialized"] != int64(1) {
		t.Fatalf("物化事实错误: %+v", facts)
	}
	if indexes, ok := mat["failedOutputIndexes"].([]int); !ok || len(indexes) != 1 || indexes[0] != 1 {
		t.Fatalf("失败输出索引错误: %+v", mat)
	}
	if wb, ok := facts["writeback"].(map[string]any); !ok || wb["state"] != "failed" || wb["nodeId"] != "n3" {
		t.Fatalf("回写事实错误: %+v", facts)
	}
	if billing, ok := facts["billing"].(map[string]any); !ok || billing["state"] != "pending_review" {
		t.Fatalf("结算事实错误: %+v", facts)
	}
	if submission, ok := facts["submission"].(map[string]any); !ok || submission["submitted"] != true || submission["taskId"] != "task-1" {
		t.Fatalf("提交事实错误: %+v", facts)
	}
	if gen, ok := facts["generation"].(map[string]any); !ok || gen["status"] != "success" || gen["taskId"] != "task-1" {
		t.Fatalf("生成事实错误: %+v", facts)
	}

	draftFacts := deliveryFactsFromResult(map[string]any{"ok": true, "nodeId": "n2", "submitted": false, "revision": float64(3)})
	if draft, ok := draftFacts["draft"].(map[string]any); !ok || draft["nodeId"] != "n2" || draft["revision"] != int64(3) || draft["submitted"] != false {
		t.Fatalf("草稿事实错误: %+v", draftFacts)
	}
	if _, hasSubmission := draftFacts["submission"]; !hasSubmission {
		t.Fatalf("草稿应包含未提交事实: %+v", draftFacts)
	}

	running := deliveryFactsFromResult(map[string]any{"ok": true, "nodeId": "n4", "taskId": "task-2", "submitted": true, "inProgress": true, "status": "loading", "billing": map[string]any{"status": "reserved"}})
	if wb, ok := running["writeback"].(map[string]any); !ok || wb["state"] != "pending" {
		t.Fatalf("运行中回写事实错误: %+v", running)
	}
	if billing, ok := running["billing"].(map[string]any); !ok || billing["state"] != "reserved" {
		t.Fatalf("运行中计费事实错误: %+v", running)
	}
	// 非法物化事实不应输出破坏前端契约的结构。
	invalidMat := deliveryFactsFromResult(map[string]any{"ok": true, "nodeId": "n5", "materialization": map[string]any{"expected": float64(1), "materialized": float64(2)}})
	if _, exists := invalidMat["materialization"]; exists {
		t.Fatalf("非法物化事实应被拒绝: %+v", invalidMat)
	}
}

func TestPiToolValidationCorrectionLimitAndReplayDedup(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	bumpStep := func(step int) {
		t.Helper()
		run, found, loadErr := svc.store.GetRun(ctx, testRunID)
		if loadErr != nil || !found || run == nil {
			t.Fatalf("load run: found=%v err=%v", found, loadErr)
		}
		fence := agentdto.RunLeaseFence{RunID: testRunID, LeaseOwner: run.LeaseOwner, LeaseEpoch: run.LeaseEpoch}
		if _, saveErr := svc.mutateStateFenced(ctx, fence, nil, func(st *runState) {
			st.Step = step
		}); saveErr != nil {
			t.Fatal(saveErr)
		}
	}
	request := func(callID string, args string) agentdto.BridgeToolValidationRequest {
		return agentdto.BridgeToolValidationRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: callID, Name: "get_node",
			Arguments: json.RawMessage(args), Code: "tool_validation_failed", Message: "nodeId：缺少必填参数",
			Issues: []agentdto.ToolValidationIssue{{Field: "nodeId", Issue: "missing_required", Expected: "必填字段", Guidance: "请补充 nodeId 后重试"}},
		}
	}
	var groupID string
	for i := 1; i <= 4; i++ {
		// 连续 3 批含参数问题的模型步允许自动纠偏，第 4 批仍错停止纠偏并明确报告。
		bumpStep(i)
		resp, err := svc.HandleToolValidation(ctx, testFence(testRunID), request("validation-"+string(rune('0'+i)), `{}`))
		if err != nil || !resp.IsError || resp.Details["code"] != "tool_validation_failed" || resp.Details["errorClass"] != agentdto.ErrorClassInvalidArguments || resp.Details["taskSubmitted"] != false || resp.Details["reason"] != agentdto.InvalidArgumentsReason {
			t.Fatalf("第 %d 次校验回报错误: %+v err=%v", i, resp.Details, err)
		}
		if resp.Details["field"] != "nodeId" || resp.Details["issue"] != "missing_required" || resp.Details["expected"] != "必填字段" {
			t.Fatalf("结构化错误字段缺失: %+v", resp.Details)
		}
		if _, hasSchema := resp.Details["parameters"]; !hasSchema {
			t.Fatalf("已暴露工具参数校验回执应附带参数契约: %+v", resp.Details)
		}
		if resp.Details["maxAttempts"] != 3 {
			t.Fatalf("纠正上限错误: %+v", resp.Details)
		}
		if i <= 3 {
			if resp.Details["correctionStatus"] != "correcting" || resp.Details["attempt"] != i || resp.Details["requiredAction"] != agentdto.RequiredActionFixArguments {
				t.Fatalf("第 %d 次纠正状态错误: %+v", i, resp.Details)
			}
		} else if resp.Details["correctionStatus"] != "exhausted" || resp.Details["requiredAction"] != agentdto.RequiredActionReportToUser {
			t.Fatalf("超过三次未标记耗尽: %+v", resp.Details)
		}
		id, _ := resp.Details["groupId"].(string)
		if id == "" || (groupID != "" && groupID != id) {
			t.Fatalf("纠正组标识不稳定: %v vs %v", groupID, resp.Details["groupId"])
		}
		groupID = id
	}
	events := findEventPayload(t, svc, testRunID, agentdto.EventToolFailed)
	if len(events) != 4 {
		t.Fatalf("应产生 4 条 tool_failed 事件: %d", len(events))
	}
	for i, payload := range events {
		if payload["code"] != "tool_validation_failed" || payload["groupId"] != groupID || int(payload["attempt"].(float64)) != i+1 || payload["correctionStatus"] == "" || payload["reason"] != agentdto.InvalidArgumentsReason {
			t.Fatalf("第 %d 条 tool_failed 载荷错误: %+v", i+1, payload)
		}
	}
	// 同一 callId 相同参数重复回报只读已有结果，不重复计数或追加事件。
	replay, err := svc.HandleToolValidation(ctx, testFence(testRunID), request("validation-1", `{}`))
	if err != nil || replay.Details["correctionStatus"] != "correcting" || len(findEventPayload(t, svc, testRunID, agentdto.EventToolFailed)) != 4 {
		t.Fatalf("重复校验回报应幂等: %+v err=%v", replay.Details, err)
	}
	conflict, err := svc.HandleToolValidation(ctx, testFence(testRunID), request("validation-1", `{"nodeId":"n1"}`))
	if err != nil || conflict.Details["code"] != "idempotency_key_conflict" {
		t.Fatalf("同 callId 异参必须冲突: %+v err=%v", conflict.Details, err)
	}
}

func TestBatchRefValidationAndQuestionsUnknownIdRejection(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	misuse, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "batch-misuse", Name: "apply_canvas_batch",
		Arguments: json.RawMessage(`{"actions":[{"ref":"a","tool":"create_text_node","arguments":{"title":"A","content":"A","sourceNodeIds":[]}},{"ref":"b","tool":"create_text_node","arguments":{"title":"B","content":"B","sourceNodeIds":["a"]}}]}`),
	})
	if err != nil || !misuse.IsError || misuse.Details["code"] != "invalid_arguments" {
		t.Fatalf("字符串误用引用应结构化拒绝: %+v err=%v", misuse.Details, err)
	}
	if misuse.Details["field"] != "actions[1].arguments.sourceNodeIds[0]" || !strings.Contains(stringValue(misuse.Details["expected"]), `{"$ref":"a"}`) || !strings.Contains(stringValue(misuse.Details["guidance"]), "当前可用引用：[a]") {
		t.Fatalf("引用错误字段/期望/建议不完整: %+v", misuse.Details)
	}
	if cards, _ := svc.ListActions(ctx, "u1", "p1", "c1"); len(cards) != 0 || canvas.applyCount() != 0 {
		t.Fatalf("校验失败前不得写画布或建审批: cards=%d apply=%d", len(cards), canvas.applyCount())
	}
	extra, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "batch-extra", Name: "apply_canvas_batch",
		Arguments: json.RawMessage(`{"actions":[{"ref":"a","tool":"create_text_node","arguments":{"title":"A","content":"A","sourceNodeIds":[]}},{"tool":"update_node","arguments":{"nodeId":{"$ref":"a","extra":1},"title":"x"}}]}`),
	})
	if err != nil || !extra.IsError || extra.Details["issue"] != "invalid_ref_usage" {
		t.Fatalf("携带额外字段的引用对象应拒绝: %+v err=%v", extra.Details, err)
	}
	forward, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "batch-forward", Name: "apply_canvas_batch",
		Arguments: json.RawMessage(`{"actions":[{"tool":"update_node","arguments":{"nodeId":{"$ref":"later"},"title":"x"}},{"ref":"later","tool":"create_text_node","arguments":{"title":"A","content":"A","sourceNodeIds":[]}}]}`),
	})
	if err != nil || !forward.IsError || forward.Details["issue"] != "forward_reference" {
		t.Fatalf("前向引用应拒绝: %+v err=%v", forward.Details, err)
	}

	invalidChoice, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "question-id", Name: "present_choices",
		Arguments: json.RawMessage(`{"questions":[{"id":"q1","question":"选哪个？","options":["A","B"]}]}`),
	})
	if err != nil || !invalidChoice.IsError || invalidChoice.Details["code"] != "invalid_arguments" || invalidChoice.Details["field"] != "questions" {
		t.Fatalf("旧 questions 参数必须拒绝: %+v err=%v", invalidChoice.Details, err)
	}
	if work, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: "c1"}, "read"); err != nil || work.Form != nil || work.Waiting != nil {
		t.Fatalf("被拒绝的表单不应登记等待或表单: %+v err=%v", work, err)
	}
}

func TestToolTimeoutCancelAndUnknownResultClassification(t *testing.T) {
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	canceled := timeoutOrCancelResult(canceledCtx, "get_node", map[string]any{"ok": true})
	if canceled == nil || canceled["code"] != agentdto.ToolDeferredCancelled || canceled["deferred"] != true || canceled["errorClass"] != agentdto.ErrorClassCancelled || canceled["requiredAction"] != agentdto.RequiredActionReportToUser {
		t.Fatalf("取消分类错误: %+v", canceled)
	}
	class := agentservice.ClassifyToolResult(canceled)
	if class.Status != agentdto.ToolStatusDeferred || class.DeferredCode != agentdto.ToolDeferredCancelled {
		t.Fatalf("取消应进入 deferred 终态: %+v", class)
	}
	deadlineCtx, cancelDeadline := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelDeadline()
	timedOut := timeoutOrCancelResult(deadlineCtx, "get_node", map[string]any{"ok": true})
	if timedOut == nil || timedOut["code"] != agentdto.ToolDeferredTimeout || timedOut["errorClass"] != agentdto.ErrorClassTimeout {
		t.Fatalf("超时分类错误: %+v", timedOut)
	}
	if unknown := timeoutOrCancelResult(deadlineCtx, "generate_image", map[string]any{"ok": true, "submitted": true, "taskId": "task-1"}); unknown == nil || unknown["pendingCode"] != agentdto.ToolPendingNeedsReview || unknown["code"] != "result_unknown" || unknown["errorClass"] != agentdto.ErrorClassUnknown || unknown["requiredAction"] != agentdto.RequiredActionReview {
		t.Fatalf("提交后超时应进入待核对而非失败/未执行: %+v", unknown)
	} else if cls := agentservice.ClassifyToolResult(unknown); cls.Status != agentdto.ToolStatusPending || cls.PendingCode != agentdto.ToolPendingNeedsReview {
		t.Fatalf("未知结果分类错误: %+v", cls)
	}
	mediaCancel := timeoutOrCancelResult(canceledCtx, "generate_video", map[string]any{"ok": true})
	if mediaCancel == nil || mediaCancel["pendingCode"] != agentdto.ToolPendingNeedsReview {
		t.Fatalf("付费工具取消不得判为未执行: %+v", mediaCancel)
	}
}

func TestApprovalFollowupSingleFlightAcrossInstances(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	db, svc := newTestService(t, ports)
	addImageNode(canvas)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	card := proposeMediaCard(t, svc)
	second := NewService(db, ports, Config{
		InstanceID: "test-instance-2", LeaseTTL: 5 * time.Second, LeaseHeartbeat: time.Second,
		RecoveryInterval: time.Second, CleanupInterval: time.Second, RunRetention: 24 * time.Hour, RunTimeout: 30 * time.Second,
	}, svc.logger, svc.metrics)
	t.Cleanup(func() { second.Close(time.Second) })
	decision := agentdto.ActionDecision{
		ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID, Version: card.Intent.Version,
		Digest: card.Intent.Digest, Key: "single-flight-key", Decision: "approved",
	}
	gate := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		target := svc
		if i%2 == 1 {
			target = second
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			if _, err := target.DecideAction(ctx, "u1", decision); err != nil {
				errs <- err
			}
		}()
	}
	close(gate)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("并发审批续跑不应报错: %v", err)
	}
	if len(media.requests) != 1 {
		t.Fatalf("并发续跑只能提交一次付费任务: %d", len(media.requests))
	}
	rows, err := svc.store.ActionCards(ctx, "u1", "p1", "c1", card.Approval.ID)
	if err != nil || len(rows) != 1 || rows[0].Attempt.State != "completed" || rows[0].Approval.State != "approved" {
		t.Fatalf("审批终态错误: %+v err=%v", rows, err)
	}
}

func TestApprovalDeferredCarriesCompletedBatchActions(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	if resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "wait-write", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"草稿","content":"正文","sourceNodeIds":[]}`),
	}); err != nil || resp.Details["code"] != "waiting_approval" {
		t.Fatalf("stage waiting failed: %+v err=%v", resp.Details, err)
	}
	if resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "read-node", Name: "get_node",
		Arguments: json.RawMessage(`{"nodeId":"n1"}`),
	}); err != nil || resp.Details["ok"] != true {
		t.Fatalf("read failed: %+v err=%v", resp.Details, err)
	}
	deferredResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "deferred-write", Name: "update_node",
		Arguments: json.RawMessage(`{"nodeId":"n1","title":"后续标题"}`),
	})
	if err != nil || deferredResp.Details["code"] != agentdto.ToolDeferredApprovalDeferred || deferredResp.Details["requiredAction"] != agentdto.RequiredActionResend || deferredResp.IsError {
		t.Fatalf("deferred write response wrong: %+v err=%v", deferredResp, err)
	}
	events := findEventPayload(t, svc, testRunID, agentdto.EventToolDeferred)
	if len(events) != 1 || events[0]["code"] != agentdto.ToolDeferredApprovalDeferred {
		t.Fatalf("deferred event missing: %+v", events)
	}
	actions, ok := events[0]["completedActions"].([]any)
	if !ok || len(actions) != 1 {
		t.Fatalf("tool_deferred 缺少 completedActions: %+v", events[0])
	}
	first, _ := actions[0].(map[string]any)
	if first["callId"] != "read-node" || first["name"] != "get_node" || first["outcome"] != "completed" {
		t.Fatalf("completedActions 字段错误: %+v", first)
	}
	snapshot, err := svc.GetRun(ctx, "u1", testRunID)
	if err != nil || snapshot.Projection == nil {
		t.Fatalf("snapshot failed: %v", err)
	}
	foundDeferred := false
	for _, entry := range snapshot.Projection.Tools {
		if entry.Kind != agentdto.EventToolDeferred {
			continue
		}
		payload := decodeProjectionPayload(t, entry.Payload)
		if payload["callId"] == "deferred-write" {
			if _, has := payload["completedActions"]; !has {
				t.Fatalf("投影 deferred 载荷缺少 completedActions: %+v", payload)
			}
			foundDeferred = true
		}
	}
	if !foundDeferred {
		t.Fatalf("投影缺少 deferred 工具: %+v", snapshot.Projection.Tools)
	}
}

func TestApprovedCanvasWaitingResumeCarriesRealDecisionAndReceipt(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	if resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "resume-canvas", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"恢复草稿","content":"正文","sourceNodeIds":[]}`),
	}); err != nil || resp.Details["code"] != "waiting_approval" {
		t.Fatalf("stage failed: %+v err=%v", resp.Details, err)
	}
	cards, err := svc.ListActions(ctx, "u1", "p1", "c1")
	if err != nil || len(cards) != 1 {
		t.Fatal(cards, err)
	}
	card := cards[0]
	waiting, found, err := svc.store.GetWaitingCallByApproval(ctx, card.Approval.ID)
	if err != nil || !found {
		t.Fatal(err)
	}
	if err := svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id=?", testRunID).Updates(map[string]any{
		"status": agentdto.RunStatusWaitingApproval, "lease_owner": "", "lease_expires_at": nil, "waiting_call_id": waiting.ID,
	}).Error; err != nil {
		t.Fatal(err)
	}
	svc.closed.Store(true)
	if _, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID, Version: card.Intent.Version,
		Digest: card.Intent.Digest, Key: "approve-resume", Decision: "approved",
	}); err != nil {
		t.Fatal(err)
	}
	waiting, _, _ = svc.store.GetWaitingCallByApproval(ctx, card.Approval.ID)
	if waiting.Status != agentdto.WaitingCallStatusReady {
		t.Fatalf("审批完成后等待应 ready: %+v", waiting)
	}
	var payload agentdto.WorkResumePayload
	if err := json.Unmarshal([]byte(waiting.ResumeJSON), &payload); err != nil || payload.Approval == nil {
		t.Fatalf("恢复载荷损坏: %+v raw=%s err=%v", payload, waiting.ResumeJSON, err)
	}
	approval := payload.Approval
	if approval.Decision != "approved" || !approval.Executed || approval.Outcome != "completed" || stringValue(approval.Result["nodeId"]) == "" || approval.NodeID == "" || approval.Result["ok"] != true {
		t.Fatalf("恢复载荷未携带真实 decision/executed/outcome/result: %+v", approval)
	}
	call, found, err := svc.store.GetToolCall(ctx, testRunID, "resume-canvas")
	if err != nil || !found || call.Status != agentdto.ToolStatusCompleted || call.Outcome != agentdto.ToolOutcomeExecuted {
		t.Fatalf("工具终态未唯一写入: %+v found=%v err=%v", call, found, err)
	}
	completedEvents := findEventPayload(t, svc, testRunID, agentdto.EventToolCompleted)
	if len(completedEvents) != 1 || completedEvents[0]["callId"] != "resume-canvas" || completedEvents[0]["outcome"] != agentdto.ToolOutcomeExecuted {
		t.Fatalf("tool_completed 事件错误: %+v", completedEvents)
	}
}

func TestToolDeadlineWritesDeferredTerminalOnce(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	db := testdb.OpenTestDB(t)
	svc := NewService(db, ports, Config{
		InstanceID: "test-timeout", LeaseTTL: 5 * time.Second, LeaseHeartbeat: time.Second,
		RecoveryInterval: time.Second, CleanupInterval: time.Second, RunRetention: 24 * time.Hour,
		RunTimeout: 30 * time.Second, ToolTimeout: time.Nanosecond,
	}, nil, nil)
	t.Cleanup(func() { svc.Close(time.Second) })
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "timeout-read", Name: "get_node",
		Arguments: json.RawMessage(`{"nodeId":"n1"}`),
	})
	if err != nil || resp.IsError || resp.Details["code"] != agentdto.ToolDeferredTimeout || resp.Details["deferred"] != true || resp.Details["errorClass"] != agentdto.ErrorClassTimeout {
		t.Fatalf("超时应写非错误 deferred 终态: %+v err=%v", resp.Details, err)
	}
	call, found, err := svc.store.GetToolCall(ctx, testRunID, "timeout-read")
	if err != nil || !found || call.Status != agentdto.ToolStatusDeferred || call.Outcome != "deferred" {
		t.Fatalf("超时调用行终态错误: %+v found=%v err=%v", call, found, err)
	}
	events := findEventPayload(t, svc, testRunID, agentdto.EventToolDeferred)
	if len(events) != 1 || events[0]["code"] != agentdto.ToolDeferredTimeout || events[0]["callId"] != "timeout-read" {
		t.Fatalf("tool_deferred 超时事件错误: %+v", events)
	}
	if len(findEventPayload(t, svc, testRunID, agentdto.EventToolFailed)) != 0 || len(findEventPayload(t, svc, testRunID, agentdto.EventToolCompleted)) != 0 {
		t.Fatalf("超时不得同时写失败或成功事件")
	}
}
