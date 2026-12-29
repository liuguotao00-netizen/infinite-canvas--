package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	agentwaiting "mfncanvas/internal/modules/agent/application/waiting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

func TestApprovalWaitingCallCreatedAndRejectionReported(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	db, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-wait", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"草稿","content":"正文","sourceNodeIds":[]}`),
	})
	if err != nil || resp.Details["code"] != "waiting_approval" {
		t.Fatalf("stage failed: %+v %v", resp, err)
	}
	cards, err := svc.ListActions(ctx, "u1", "p1", "c1")
	if err != nil || len(cards) != 1 {
		t.Fatalf("cards: %+v %v", cards, err)
	}
	card := cards[0]
	waiting, found, err := svc.store.GetWaitingCallByApproval(ctx, card.Approval.ID)
	if err != nil || !found || waiting == nil || waiting.Status != agentdto.WaitingCallStatusWaiting || agentwaiting.NormalizeKind(waiting) != agentdto.WaitingCallKindApproval {
		t.Fatalf("approval waiting call missing: %+v found=%v err=%v", waiting, found, err)
	}
	// 模拟 API Run 暂停在等待审批；拒绝结果写入后由恢复 worker 唤醒，画布零写入。
	if err := db.Model(&agentmodel.AgentRun{}).Where("id=?", testRunID).Updates(map[string]any{"status": agentdto.RunStatusWaitingApproval, "lease_owner": "", "lease_expires_at": nil}).Error; err != nil {
		t.Fatal(err)
	}
	svc.closed.Store(true) // 测试只验证持久化唤醒状态，不启动真实 Node 进程。
	done, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: card.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: card.Intent.Version, Digest: card.Intent.Digest, Decision: "rejected", Key: "reject-1", Reason: "方向不对",
	})
	if err != nil || done.Attempt.State != "closed" || canvas.applyCount() != 0 {
		t.Fatalf("reject result: %+v %v apply=%d", done, err, canvas.applyCount())
	}
	waiting, found, err = svc.store.GetWaitingCallByApproval(ctx, card.Approval.ID)
	if err != nil || !found || waiting == nil || waiting.Status != agentdto.WaitingCallStatusReady {
		t.Fatalf("rejected waiting call not ready: %+v found=%v err=%v", waiting, found, err)
	}
	var payload agentdto.WorkResumePayload
	if err := json.Unmarshal([]byte(waiting.ResumeJSON), &payload); err != nil || !payload.Rejected || payload.Reason != "方向不对" || payload.Approval == nil || payload.Approval.Decision != "rejected" {
		t.Fatalf("rejection payload wrong: %+v raw=%s err=%v", payload, waiting.ResumeJSON, err)
	}
	run, found, err := svc.store.GetRun(ctx, testRunID)
	if err != nil || !found || run.Status != agentdto.RunStatusQueued {
		t.Fatalf("run not queued after rejection: %+v found=%v err=%v", run, found, err)
	}
}

func TestMediaQuoteEditCreatesNewVersionAndInvalidatesOldApproval(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	canvas.mu.Lock()
	canvas.project.Nodes = append(canvas.project.Nodes, map[string]any{
		"id": "image-old", "type": "image", "title": "旧图",
		"position": map[string]any{"x": 0, "y": 0}, "width": 420.0, "height": 236.0,
		"metadata": map[string]any{"content": "", "prompt": "旧提示词", "status": "idle", "model": "image-model", "channelId": "ch-1"},
	})
	canvas.mu.Unlock()
	ctx := context.Background()
	card, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "c1", Execution: "exec-edit", CallID: "call-edit", Name: "generate_image",
		Args: map[string]any{"nodeId": "image-old", "prompt": "旧提示词", "sourceNodeIds": []any{}},
	})
	if err != nil || card.Intent.Stage != "media" || card.Approval.State != "pending" {
		t.Fatalf("stage media card: %+v %v", card, err)
	}
	waitingBefore, found, err := svc.store.GetWaitingCallByApproval(ctx, card.Approval.ID)
	if err != nil || !found || waitingBefore == nil || waitingBefore.Status != agentdto.WaitingCallStatusWaiting {
		t.Fatalf("media waiting missing: %+v found=%v err=%v", waitingBefore, found, err)
	}
	selection := agentdto.ModelSelection{ChannelID: "ch-2", ModelKey: "image-2"}
	next, err := svc.ReviseAction(ctx, "u1", agentdto.ActionEditRequest{
		ApprovalID: card.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: card.Intent.Version, Digest: card.Intent.Digest,
		Args: map[string]any{"prompt": "新提示词", "size": "16:9"}, Selection: &selection,
	})
	if err != nil || next.Intent.Version != card.Intent.Version+1 || next.Approval.State != "pending" || next.Intent.Stage != "media" {
		t.Fatalf("revise media card: %+v %v", next, err)
	}
	old, err := svc.store.ActionCards(ctx, "u1", "p1", "c1", card.Approval.ID)
	if err != nil || len(old) != 1 || old[0].Approval.State != "invalidated" || old[0].Attempt.State != "closed" {
		t.Fatalf("old approval must be invalidated: %+v %v", old, err)
	}
	waitingAfter, found, err := svc.store.GetWaitingCallByApproval(ctx, next.Approval.ID)
	if err != nil || !found || waitingAfter == nil || waitingAfter.ID != waitingBefore.ID || waitingAfter.Status != agentdto.WaitingCallStatusWaiting {
		t.Fatalf("waiting call must move to new approval: %+v found=%v err=%v", waitingAfter, found, err)
	}
	if len(media.requests) != 0 {
		t.Fatalf("revision must not execute payment: %d", len(media.requests))
	}
	if !strings.Contains(next.Intent.Command, "新提示词") || !strings.Contains(next.Intent.Command, "image-2") {
		t.Fatalf("new frozen command not updated: %s", next.Intent.Command)
	}
}

func TestRecoveryReplaysApprovedReadyAndObservesUnconfirmedCanvas(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	canvas.mu.Lock()
	canvas.project.Nodes = append(canvas.project.Nodes, map[string]any{
		"id": "image-recover", "type": "image", "title": "恢复图",
		"position": map[string]any{"x": 0, "y": 0}, "width": 420.0, "height": 236.0,
		"metadata": map[string]any{"content": "", "prompt": "恢复提示词", "status": "idle", "model": "image-model", "channelId": "ch-1"},
	})
	canvas.mu.Unlock()
	ctx := context.Background()
	card, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "c1", Execution: "exec-recover", CallID: "call-recover", Name: "generate_image",
		Args: map[string]any{"nodeId": "image-recover", "prompt": "恢复提示词", "sourceNodeIds": []any{}},
	})
	if err != nil || card.Intent.Stage != "media" {
		t.Fatalf("stage recover card: %+v %v", card, err)
	}
	// 模拟批准已提交但进程在执行前崩溃：仅审批状态和 ready attempt 已落库。
	if err := svc.store.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: card.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: card.Intent.Version, Digest: card.Intent.Digest, Decision: "approved", Key: "recover-key",
	}, "approved", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	recoverCards, recoverErr := svc.store.RecoveryCards(ctx, time.Now().UTC().Add(time.Minute))
	if recoverErr != nil || len(recoverCards) != 1 || recoverCards[0].Attempt.State != "ready" {
		t.Fatalf("recovery scan did not select approved ready card: %+v err=%v", recoverCards, recoverErr)
	}
	svc.observePendingDeliveries(ctx, time.Now().UTC().Add(time.Minute))
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rows, _ := svc.store.ActionCards(ctx, "u1", "p1", "c1", card.Approval.ID)
		if media.requestCount() == 1 && len(rows) == 1 && rows[0].Attempt.State == "completed" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if media.requestCount() != 1 {
		t.Fatalf("approved ready media attempt should execute once, requests=%d", media.requestCount())
	}
	rows, _ := svc.store.ActionCards(ctx, "u1", "p1", "c1", card.Approval.ID)
	if len(rows) != 1 || rows[0].Attempt.State != "completed" {
		t.Fatalf("recover media result: %+v", rows)
	}

	// 画布写入回执丢失（unconfirmed）时，observe 使用同一动作键补执行/回读，不新建第二次动作。
	insertActiveRun(t, svc, nil)
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-observe", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"可恢复草稿","content":"正文","sourceNodeIds":[]}`),
	})
	if err != nil || resp.Details["code"] != "waiting_approval" {
		t.Fatalf("stage observe draft: %+v %v", resp, err)
	}
	cards, _ := svc.ListActions(ctx, "u1", "p1", "c1")
	var canvasCard agentdto.ActionCard
	for _, c := range cards {
		if c.Intent.CallID == "call-observe" {
			canvasCard = c
		}
	}
	canvas.mu.Lock()
	canvas.applyError = errors.New("injected canvas failure")
	canvas.mu.Unlock()
	first, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: canvasCard.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: canvasCard.Intent.Version, Digest: canvasCard.Intent.Digest, Decision: "approved", Key: "observe-key",
	})
	if err != nil || first.Attempt.State != "unconfirmed" {
		t.Fatalf("canvas failure should be unconfirmed: %+v %v", first, err)
	}
	canvas.mu.Lock()
	canvas.applyError = nil
	canvas.mu.Unlock()
	obs, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: canvasCard.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: canvasCard.Intent.Version, Digest: canvasCard.Intent.Digest, Decision: "observe", Key: "observe-key",
	})
	if err != nil || obs.Attempt.State != "completed" {
		t.Fatalf("canvas observe recovery failed: %+v %v", obs, err)
	}
}

func TestAutoGenerateOffExplicitSubmitToExistingNodePreparesPayment(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	first, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "draft-off", Name: "generate_image",
		Arguments: json.RawMessage(`{"prompt":"猫","sourceNodeIds":[]}`),
	})
	if err != nil || first.Details["code"] != "waiting_approval" {
		t.Fatalf("media stage should require approval: %+v %v", first, err)
	}
	rows, err := svc.ListActions(ctx, "u1", "p1", "c1")
	if err != nil {
		t.Fatal(err)
	}
	foundMedia := false
	for _, row := range rows {
		if row.Intent.Stage == "media" && row.Approval.State == "pending" {
			foundMedia = true
		}
	}
	if !foundMedia || len(media.requests) != 0 || canvas.applyCount() != 0 {
		t.Fatalf("expected pending media quote without side effects: rows=%+v applies=%d requests=%d", rows, canvas.applyCount(), len(media.requests))
	}
	details := approveStage(t, svc, "media")
	if details["ok"] != true || details["submitted"] != true || len(media.requests) != 1 || canvas.applyCount() < 1 {
		t.Fatalf("approved media submit failed: %+v applies=%d requests=%d", details, canvas.applyCount(), len(media.requests))
	}
}

func TestBatchCanvasGroupSingleApprovalAndExpandRefs(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-batch", Name: "apply_canvas_batch",
		Arguments: json.RawMessage(`{"actions":[{"ref":"a","tool":"create_text_node","arguments":{"title":"一组A","content":"A","sourceNodeIds":[]}},{"ref":"b","tool":"create_text_node","arguments":{"title":"一组B","content":"B","sourceNodeIds":[{"$ref":"a"}]}},{"tool":"update_node","arguments":{"nodeId":{"$ref":"b"},"title":"一组B-改"}}]}`),
	})
	if err != nil || resp.Details["code"] != "waiting_approval" {
		t.Fatalf("batch stage: %+v %v", resp, err)
	}
	cards, err := svc.ListActions(ctx, "u1", "p1", "c1")
	if err != nil || len(cards) != 1 || cards[0].Intent.Tool != "apply_canvas_batch" {
		t.Fatalf("batch must produce one approval group: %+v %v", cards, err)
	}
	var command frozenCanvas
	if err := json.Unmarshal([]byte(cards[0].Intent.Command), &command); err != nil {
		t.Fatal(err)
	}
	if len(command.Operations) != 4 {
		t.Fatalf("batch operations should include two creates, one connection and one patch: %d %+v", len(command.Operations), command.Operations)
	}
	if len(media.requests) != 0 || canvas.applyCount() != 0 {
		t.Fatal("staging batch must not execute")
	}
	svc.closed.Store(true)
	approveStage(t, svc, "canvas")
	project, err := canvas.GetProject(ctx, "u1", "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(project.Nodes) != 4 || len(project.Connections) != 1 {
		t.Fatalf("batch apply mismatch: nodes=%d connections=%d", len(project.Nodes), len(project.Connections))
	}
	if canvas.applyCount() != 1 || len(canvas.applies[0]) != 4 {
		t.Fatalf("batch must commit atomically once: applies=%+v", canvas.applies)
	}
}

func TestAdviceStepRequiresUserAcknowledgmentAndDedupesForm(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	scope := agentdto.WorkRequest{Project: "p1", Conversation: "c1"}
	proposed, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{
		Project: "p1", Conversation: "c1",
		Steps: []agentdto.WorkStep{
			{ID: "advice", Title: "建议先确定画风", Stage: "advice"},
			{ID: "draft", Title: "创建草稿", Stage: "canvas", Tool: "create_text_node", Depends: []string{"advice"}},
		},
	}, "propose")
	if err != nil || len(proposed.Steps) != 2 || proposed.Steps[0].State != "ready" || proposed.Steps[1].State != "blocked" {
		t.Fatalf("advice proposal: %+v %v", proposed, err)
	}
	if cards, err := svc.ListActions(ctx, "u1", "p1", "c1"); err != nil || len(cards) != 0 {
		t.Fatalf("advice must not create action card: %+v %v", cards, err)
	}
	acked, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: "c1", Version: proposed.Version, StepID: "advice"}, "acknowledge")
	if err != nil || acked.Steps[0].State != "completed" || acked.Steps[0].Task != "" || acked.Steps[0].Product != "" || acked.Steps[1].State != "ready" {
		t.Fatalf("advice acknowledge: %+v %v", acked, err)
	}
	replay, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: "c1", Version: acked.Version, StepID: "advice"}, "acknowledge")
	if err != nil || replay.Version != acked.Version {
		t.Fatalf("advice ack should be idempotent: %+v v=%v err=%v", replay, acked.Version, err)
	}
	// 表单确认点回答后不得原样再次询问；换一个确认点仍可继续。
	fields := []agentdto.WorkField{{ID: "style", Label: "画风", Kind: "single", Options: []string{"写实", "动画"}}}
	form, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: "c1", Version: acked.Version, Runtime: "external", Execution: "assistant-form", CallID: "call-form", Fields: fields}, "propose")
	if err != nil || form.Form == nil || form.Form.Fingerprint == "" {
		t.Fatalf("form propose: %+v %v", form, err)
	}
	answered, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{
		Project: "p1", Conversation: "c1", Version: form.Version, WaitingCallID: form.Waiting.ID, FormID: form.Form.ID, FormVersion: form.Form.Version,
		Answers: map[string]json.RawMessage{"style": json.RawMessage(`"写实"`)},
	}, "answer")
	if err != nil || answered.Form.State != "answered" || len(answered.Confirmations) != 1 {
		t.Fatalf("form answer: %+v %v", answered, err)
	}
	if _, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: "c1", Version: answered.Version, Runtime: "external", Execution: "assistant-form", CallID: "call-form-dup", Fields: fields}, "propose"); err == nil {
		t.Fatal("duplicate confirmation point must be rejected")
	}
	next, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{
		Project: "p1", Conversation: "c1", Version: answered.Version, Runtime: "external", Execution: "assistant-form", CallID: "call-form-next",
		Fields: []agentdto.WorkField{{ID: "style2", Label: "第二确认点", Kind: "text"}},
	}, "propose")
	if err != nil || next.Form == nil {
		t.Fatalf("new confirmation point should proceed: %+v %v", next, err)
	}
	if cards, _ := svc.ListActions(ctx, "u1", "p1", "c1"); len(cards) != 0 || canvas.applyCount() != 0 || len(media.requests) != 0 {
		t.Fatal("planning/forms must not write canvas or create paid tasks")
	}
	_ = scope
}

func TestExpiredApprovedReadyActionClosesAndWakesWaiting(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	db, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-expiry", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"过期草稿","content":"正文","sourceNodeIds":[]}`),
	})
	if err != nil || resp.Details["code"] != "waiting_approval" {
		t.Fatalf("stage expiry draft: %+v %v", resp, err)
	}
	cards, err := svc.ListActions(ctx, "u1", "p1", "c1")
	if err != nil || len(cards) != 1 {
		t.Fatalf("cards: %+v %v", cards, err)
	}
	card := cards[0]
	if err := svc.store.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: card.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: card.Intent.Version, Digest: card.Intent.Digest, Decision: "approved", Key: "expired-approved-key",
	}, "approved", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&agentmodel.AgentRun{}).Where("id=?", testRunID).Updates(map[string]any{"status": agentdto.RunStatusWaitingApproval, "lease_owner": "", "lease_expires_at": nil}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&agentmodel.Approval{}).Where("id=?", card.Approval.ID).Update("expires_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	svc.closed.Store(true)
	svc.observePendingDeliveries(ctx, time.Now().UTC())
	rows, _ := svc.store.ActionCards(ctx, "u1", "p1", "c1", card.Approval.ID)
	if len(rows) != 1 || rows[0].Approval.State != "expired" || rows[0].Attempt.State != "closed" {
		t.Fatalf("expired approved action must close without executing: %+v", rows)
	}
	if canvas.applyCount() != 0 {
		t.Fatalf("expired approved action must not execute: %d", canvas.applyCount())
	}
	waiting, found, err := svc.store.GetWaitingCallByApproval(ctx, card.Approval.ID)
	if err != nil || !found || waiting == nil || waiting.Status != agentdto.WaitingCallStatusReady {
		t.Fatalf("waiting call not finished on expiry: %+v found=%v err=%v", waiting, found, err)
	}
	var payload agentdto.WorkResumePayload
	if err := json.Unmarshal([]byte(waiting.ResumeJSON), &payload); err != nil || payload.Approval == nil || payload.Approval.Decision != "expired" || !payload.Rejected {
		t.Fatalf("expiry payload wrong: %+v raw=%s err=%v", payload, waiting.ResumeJSON, err)
	}
}

func TestCodexApprovalWaitingClaimReturnsApprovalReceipt(t *testing.T) {
	ports, _, _, _, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	card, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "c1", Execution: "exec-codex-approval", CallID: "call-codex-approval", Name: "create_text_node",
		Args: map[string]any{"title": "Codex草稿", "content": "内容", "sourceNodeIds": []any{}},
	})
	if err != nil || card.Approval.State != "pending" {
		t.Fatalf("stage codex approval: %+v %v", card, err)
	}
	waiting, found, err := svc.store.GetWaitingCallByApproval(ctx, card.Approval.ID)
	if err != nil || !found || waiting == nil || waiting.Runtime != "external" {
		t.Fatalf("codex waiting missing: %+v found=%v err=%v", waiting, found, err)
	}
	approved, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: card.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: card.Intent.Version, Digest: card.Intent.Digest, Decision: "approved", Key: "codex-approval-key",
	})
	if err != nil || approved.Attempt.State != "completed" {
		t.Fatalf("approve codex draft: %+v %v", approved, err)
	}
	claimed, err := svc.ResumeWorkWaiting(ctx, "u1", agentdto.WorkResumeRequest{Project: "p1", Conversation: "c1", WaitingCallID: waiting.ID, Action: "claim"})
	if err != nil || claimed.Waiting == nil || claimed.Waiting.Resume == nil || claimed.Waiting.Resume.Approval == nil || !claimed.Waiting.Resume.Approval.Executed || claimed.Waiting.Resume.Approval.Result["nodeId"] == "" {
		t.Fatalf("codex approval receipt claim: %+v %v", claimed, err)
	}
	complete := agentdto.WorkResumeRequest{Project: "p1", Conversation: "c1", WaitingCallID: waiting.ID, Action: "complete", ResumeEpoch: claimed.Waiting.ResumeEpoch}
	done, err := svc.ResumeWorkWaiting(ctx, "u1", complete)
	if err != nil || done.Waiting == nil || done.Waiting.Status != agentdto.WaitingCallStatusResumed {
		t.Fatalf("codex approval complete: %+v %v", done, err)
	}
	if len(media.requests) != 0 {
		t.Fatal("draft approval must not create media task")
	}
}

func TestApprovedMediaRunningReturnsPromptlyAndReportsRunningOutcome(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	canvas.mu.Lock()
	canvas.project.Nodes = append(canvas.project.Nodes, map[string]any{
		"id": "image-run", "type": "image", "title": "运行图",
		"position": map[string]any{"x": 0, "y": 0}, "width": 420.0, "height": 236.0,
		"metadata": map[string]any{"content": "", "prompt": "运行提示词", "status": "idle", "model": "image-model", "channelId": "ch-1", "composerContent": "运行提示词"},
	})
	canvas.mu.Unlock()
	media.result = agentdto.MediaTaskResult{TaskID: "task-running-1", Status: "running"}
	ctx := context.Background()
	card, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "c1", Execution: "exec-running", CallID: "call-running", Name: "generate_image",
		Args: map[string]any{"nodeId": "image-run", "prompt": "运行提示词", "sourceNodeIds": []any{}},
	})
	if err != nil || card.Intent.Stage != "media" {
		t.Fatalf("stage running media: %+v %v", card, err)
	}
	svc.closed.Store(true)
	started := time.Now()
	decided, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: card.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: card.Intent.Version, Digest: card.Intent.Digest, Decision: "approved", Key: "running-key",
	})
	if err != nil || time.Since(started) > 2*time.Second {
		t.Fatalf("running media approval should return promptly: %+v err=%v elapsed=%s", decided, err, time.Since(started))
	}
	if decided.Approval.State != "approved" || decided.Attempt.State != agentdto.AttemptStateRunning || len(media.requests) != 1 {
		t.Fatalf("running media decision state wrong: %+v requests=%d", decided, len(media.requests))
	}
	waiting, found, err := svc.store.GetWaitingCallByApproval(ctx, card.Approval.ID)
	if err != nil || !found || waiting == nil || waiting.Status != agentdto.WaitingCallStatusReady {
		t.Fatalf("running media waiting should be ready: %+v found=%v err=%v", waiting, found, err)
	}
	var payload agentdto.WorkResumePayload
	if err := json.Unmarshal([]byte(waiting.ResumeJSON), &payload); err != nil || payload.Approval == nil {
		t.Fatalf("running media payload invalid: %+v raw=%s err=%v", payload, waiting.ResumeJSON, err)
	}
	if payload.Approval.Executed || payload.Approval.Outcome != "running" || payload.Approval.Result["taskId"] != "task-running-1" || payload.Approval.Result["inProgress"] != true {
		t.Fatalf("running media payload wrong: %+v", payload.Approval)
	}
	if payload.Rejected || payload.Reason != "生成任务已提交，正在运行" {
		t.Fatalf("running media reason wrong: %+v raw=%s", payload, waiting.ResumeJSON)
	}
}

func TestAgentMediaNodeStoresFullPromptAndGenerationSpec(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	prompt := "动漫风格，一只可爱的鹈鹕骑着自行车在乡间小路上，明亮蓝天，柔和卡通渲染，侧面跟拍。"
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-prompt", Name: "generate_video",
		Arguments: json.RawMessage(`{"title":"动漫鹈鹕骑车","prompt":"` + prompt + `","sourceNodeIds":[],"seconds":6,"size":"16:9"}`),
	})
	if err != nil || resp.Details["code"] != "waiting_approval" {
		t.Fatalf("stage video draft: %+v %v", resp, err)
	}
	approveStage(t, svc, "media")
	nodes, err := canvas.GetProject(ctx, "u1", "p1")
	if err != nil {
		t.Fatal(err)
	}
	var mediaNode map[string]any
	for _, node := range nodes.Nodes {
		if stringValue(node["title"]) == "动漫鹈鹕骑车" {
			mediaNode = node
		}
	}
	if mediaNode == nil {
		t.Fatalf("video node missing: %+v", nodes.Nodes)
	}
	meta, _ := mediaNode["metadata"].(map[string]any)
	if meta["prompt"] != prompt || meta["composerContent"] != prompt {
		t.Fatalf("node prompt must keep full text: %+v", meta)
	}
	spec, _ := meta["generationSpec"].(map[string]any)
	if spec == nil || spec["prompt"] != prompt || spec["mode"] != "video" || spec["textInputMode"] != "prompt-only" {
		t.Fatalf("generationSpec wrong: %+v", meta["generationSpec"])
	}
	options, _ := spec["options"].(map[string]any)
	if fmt.Sprint(options["durationSeconds"]) != "6" || options["size"] != "16:9" {
		t.Fatalf("generationSpec options wrong: %+v", options)
	}
}

func TestReconcileDoesNotPrematurelySettleClaimedApprovalWaiting(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	db, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-race", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"并发测试","content":"正文","sourceNodeIds":[]}`),
	})
	if err != nil || resp.Details["code"] != "waiting_approval" {
		t.Fatalf("stage race card: %+v %v", resp, err)
	}
	cards, err := svc.ListActions(ctx, "u1", "p1", "c1")
	if err != nil || len(cards) != 1 {
		t.Fatal(cards, err)
	}
	card := cards[0]
	if err := db.Model(&agentmodel.AgentRun{}).Where("id=?", testRunID).Updates(map[string]any{"status": agentdto.RunStatusWaitingApproval, "lease_owner": "", "lease_expires_at": nil}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.store.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: card.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: card.Intent.Version, Digest: card.Intent.Digest, Decision: "approved", Key: "race-key",
	}, "approved", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&agentmodel.ExecutionAttempt{}).Where("intent_id=?", card.Intent.ID).Update("state", "claimed").Error; err != nil {
		t.Fatal(err)
	}
	svc.reconcileWaitingAfterAnswer(ctx)
	waiting, found, err := svc.store.GetWaitingCallByApproval(ctx, card.Approval.ID)
	if err != nil || !found || waiting == nil || waiting.Status != agentdto.WaitingCallStatusWaiting {
		t.Fatalf("claimed approval must stay waiting for execution finisher: %+v found=%v err=%v", waiting, found, err)
	}
	run, found, err := svc.store.GetRun(ctx, testRunID)
	if err != nil || !found || run.Status != agentdto.RunStatusWaitingApproval {
		t.Fatalf("run must not be woke before execution settles: %+v found=%v err=%v", run, found, err)
	}
}
