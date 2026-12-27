package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

func seedExpiredWaitingRun(t *testing.T, svc *Service, runID, userID, projectID, conversationID string, expires time.Time) *agentmodel.WaitingCall {
	t.Helper()
	now := time.Now().UTC()
	state := &runState{Prompt: "等待表单", AgentState: initialAgentState()}
	waiting := &agentmodel.WaitingCall{
		ID: "wait-" + runID, UserID: userID, ProjectID: projectID, ConversationID: conversationID,
		Runtime: "api", RunID: runID, CallID: "call-" + runID, ToolName: "present_choices",
		FormID: "form-" + runID, FormVersion: 1, Status: agentdto.WaitingCallStatusWaiting,
		ArgumentsJSON: `{"fields":[]}`, ExpiresAt: expires, CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-2 * time.Minute),
	}
	state.WaitingCallID = waiting.ID
	run := &agentdto.AgentRun{
		ID: runID, UserID: userID, ProjectID: projectID, ConversationID: conversationID,
		Status: agentdto.RunStatusWaitingInput, IdempotencyKey: "idem-" + runID, RequestHash: "hash",
		ModelSelectionJSON: `{"logicalModelId":"logical-1"}`, AgentTurnID: "turn-" + runID, MaxSteps: 10,
		StateJSON: encodeRunState(state), WaitingCallID: waiting.ID, Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := svc.store.CreateRun(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.CreateWaitingCall(context.Background(), waiting); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.store.CreateToolCall(context.Background(), &agentdto.AgentToolCall{
		ID: "tool-" + runID, RunID: runID, CallID: waiting.CallID, ToolName: waiting.ToolName,
		ArgumentsJSON: waiting.ArgumentsJSON, Status: agentdto.ToolStatusPending, WaitingCallID: waiting.ID,
		CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now.Add(-2 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	return waiting
}

func TestExpiredWaitingCallsOverOnePageExpireAndReleaseProjectActivity(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	svc.closed.Store(true)
	ctx := context.Background()
	now := time.Now().UTC()
	apiRunID := "run-expired-api"
	apiWaiting := seedExpiredWaitingRun(t, svc, apiRunID, "u1", "p1", "c1", now.Add(-3*time.Minute))
	for i := 0; i < 130; i++ {
		expires := now.Add(-time.Duration(10+i) * time.Second)
		err := svc.store.CreateWaitingCall(ctx, &agentmodel.WaitingCall{
			ID: fmt.Sprintf("wait-ext-%03d", i), UserID: "u1", ProjectID: "p1", ConversationID: fmt.Sprintf("c-ext-%03d", i),
			Runtime: "external", RunID: fmt.Sprintf("ext-run-%03d", i), CallID: fmt.Sprintf("ext-call-%03d", i),
			ToolName: "present_choices", FormID: fmt.Sprintf("form-ext-%03d", i), FormVersion: 1,
			Status: agentdto.WaitingCallStatusWaiting, ArgumentsJSON: `{"fields":[]}`,
			ExpiresAt: expires, CreatedAt: expires.Add(-time.Hour), UpdatedAt: expires.Add(-time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	stillActive := &agentmodel.WaitingCall{
		ID: "wait-still-active", UserID: "u1", ProjectID: "p1", ConversationID: "c-active",
		Runtime: "external", RunID: "ext-run-active", CallID: "ext-call-active",
		ToolName: "present_choices", FormID: "form-still-active", FormVersion: 1,
		Status: agentdto.WaitingCallStatusWaiting, ArgumentsJSON: `{"fields":[]}`,
		ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
	}
	if err := svc.store.CreateWaitingCall(ctx, stillActive); err != nil {
		t.Fatal(err)
	}

	// 仓库查询必须支持分页，过期与活跃候选按同一时间点互斥且不重复。
	firstPage, err := svc.store.ExpiredWaitingCalls(ctx, now, time.Time{}, "", 100)
	if err != nil || len(firstPage) != 100 {
		t.Fatalf("expired first page len=%d err=%v", len(firstPage), err)
	}
	nextPage, err := svc.store.ExpiredWaitingCalls(ctx, now, firstPage[len(firstPage)-1].ExpiresAt, firstPage[len(firstPage)-1].ID, 100)
	if err != nil || len(nextPage) != 31 {
		t.Fatalf("expired second page len=%d err=%v", len(nextPage), err)
	}
	activePage, err := svc.store.PendingWaitingCalls(ctx, now, time.Time{}, "", 100)
	if err != nil || len(activePage) != 1 || activePage[0].ID != stillActive.ID {
		t.Fatalf("active page=%+v err=%v", activePage, err)
	}

	svc.reconcileWaitingAfterAnswer(ctx)

	var expiredCount int64
	if err := svc.store.DB().Model(&agentmodel.WaitingCall{}).Where("status = ?", agentdto.WaitingCallStatusExpired).Count(&expiredCount).Error; err != nil || expiredCount != 131 {
		t.Fatalf("expired count=%d err=%v", expiredCount, err)
	}
	remaining, found, err := svc.store.GetWaitingCallByID(ctx, stillActive.ID)
	if err != nil || !found || remaining.Status != agentdto.WaitingCallStatusWaiting {
		t.Fatalf("未到期等待不应被过期: %+v found=%v err=%v", remaining, found, err)
	}
	run, found, err := svc.store.GetRun(ctx, apiRunID)
	if err != nil || !found || run.Status != agentdto.RunStatusCancelled || run.WaitingCallID != "" {
		t.Fatalf("过期等待Run未取消/指针未清理: %+v err=%v", run, err)
	}
	if run.ErrorCode != "waiting_input_expired" {
		t.Fatalf("过期Run错误码异常: %+v", run)
	}
	call, found, err := svc.store.GetToolCall(ctx, apiRunID, apiWaiting.CallID)
	if err != nil || !found || call.Status != agentdto.ToolStatusDeferred {
		t.Fatalf("过期等待工具调用未释放为 deferred: %+v err=%v", call, err)
	}
	if activity, active, err := svc.ProjectActivity(ctx, "u1", "p1"); err != nil || active {
		t.Fatalf("已结束等待仍占用画布: %+v active=%v err=%v", activity, active, err)
	}
	// 迟到答案/恢复领取/旧租约写入均不能把已过期等待重新变为可授权恢复。
	ready, err := svc.store.MarkWaitingCallReady(ctx, apiWaiting.ID, apiWaiting.FormID, apiWaiting.FormVersion, `{}`, time.Now().UTC())
	if err != nil || ready {
		t.Fatalf("过期等待不得重新 ready: ok=%v err=%v", ready, err)
	}
	if claimed, err := svc.store.ClaimWaitingCallResume(ctx, apiWaiting.ID, apiWaiting.FormID, apiWaiting.FormVersion, 1, time.Now().UTC()); err != nil || claimed {
		t.Fatalf("过期等待不得被恢复领取: ok=%v err=%v", claimed, err)
	}
	if err := svc.failRun(apiRunID, "late-owner", 99, "late_write", "迟到写入"); !errors.Is(err, ErrStaleLease) && !errors.Is(err, ErrRunClosed) {
		t.Fatalf("旧执行者迟到写入必须被拒绝: %v", err)
	}
	if current, _, _ := svc.store.GetRun(ctx, apiRunID); current.Status != agentdto.RunStatusCancelled {
		t.Fatalf("迟到写入改写了终态: %+v", current)
	}
	if len(media.requests) != 0 || canvas.applyCount() != 0 {
		t.Fatalf("过期清理不得创建任务或写画布: media=%d canvas=%d", len(media.requests), canvas.applyCount())
	}
}

func TestExpiredAnswerRejectedAndReadyWaitingNotExpired(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	svc.closed.Store(true)
	ctx := context.Background()
	insertActiveRun(t, svc, nil)
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-expire-answer", Name: "present_choices",
		Arguments: []byte(`{"workVersion":0,"fields":[{"id":"color","label":"颜色","kind":"single","options":["蓝色","红色"]}]}`),
	})
	if err != nil || resp.Details["waitingCallId"] == "" {
		t.Fatalf("创建等待失败: %+v err=%v", resp, err)
	}
	if err := svc.completeRun(testRunID, "owner-1", 1); err != nil {
		t.Fatal(err)
	}
	work, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: "c1"}, "read")
	if err != nil || work.Form == nil || work.Waiting == nil {
		t.Fatalf("读取等待失败: %+v err=%v", work, err)
	}
	// 等待已到期：迟到回答必须冲突且整体回滚，不能消费表单或唤醒 Run。
	if err := svc.store.DB().Model(&agentmodel.WaitingCall{}).
		Where("id = ?", work.Waiting.ID).Update("expires_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	answer := agentdto.WorkRequest{
		Project: "p1", Conversation: "c1", Version: work.Version, WaitingCallID: work.Waiting.ID,
		FormID: work.Form.ID, FormVersion: work.Form.Version,
		Answers: map[string]json.RawMessage{"color": []byte(`"蓝色"`)},
	}
	if _, err := svc.ConversationWork(ctx, "u1", answer, "answer"); err == nil {
		t.Fatal("过期等待不能回答")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Reason != kernel.ReasonIdempotencyKeyConflict {
		t.Fatalf("过期回答应返回冲突: %v", err)
	}
	waiting, _, _ := svc.store.GetWaitingCallByID(ctx, work.Waiting.ID)
	if waiting.Status != agentdto.WaitingCallStatusWaiting {
		t.Fatalf("失败回答不得消费等待: %+v", waiting)
	}
	run, _, _ := svc.store.GetRun(ctx, testRunID)
	if run.Status != agentdto.RunStatusWaitingInput {
		t.Fatalf("失败回答不得改变 Run: %+v", run)
	}
	svc.reconcileWaitingAfterAnswer(ctx)
	run, _, _ = svc.store.GetRun(ctx, testRunID)
	if run.Status != agentdto.RunStatusCancelled {
		t.Fatalf("过期扫描应取消 Run: %+v", run)
	}

	// 已 ready 的等待不能被后续过期扫描覆盖成 expired 或取消 Run。
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.ID = "run-ready-1"
		run.IdempotencyKey = "idem-ready-1"
		run.ConversationID = "c-ready"
	})
	resp, err = svc.HandleTool(ctx, testFence("run-ready-1"), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: "run-ready-1", CallID: "call-ready", Name: "present_choices",
		Arguments: []byte(`{"workVersion":0,"fields":[{"id":"size","label":"尺寸","kind":"single","options":["1:1","16:9"]}]}`),
	})
	if err != nil || resp.Details["waitingCallId"] == "" {
		t.Fatalf("创建第二个等待失败: %+v err=%v", resp, err)
	}
	if err := svc.completeRun("run-ready-1", "owner-1", 1); err != nil {
		t.Fatal(err)
	}
	work, err = svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: "c-ready"}, "read")
	if err != nil || work.Waiting == nil || work.Waiting.RunID != "run-ready-1" {
		t.Fatalf("读取第二个等待失败: %+v err=%v", work, err)
	}
	if _, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{
		Project: "p1", Conversation: "c-ready", Version: work.Version, WaitingCallID: work.Waiting.ID,
		FormID: work.Form.ID, FormVersion: work.Form.Version,
		Answers: map[string]json.RawMessage{"size": []byte(`"1:1"`)},
	}, "answer"); err != nil {
		t.Fatalf("未到期回答应成功: %v", err)
	}
	readyWaiting, _, _ := svc.store.GetWaitingCallByID(ctx, work.Waiting.ID)
	if err := svc.store.DB().Model(&agentmodel.WaitingCall{}).Where("id = ?", readyWaiting.ID).
		Update("expires_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	svc.reconcileWaitingAfterAnswer(ctx)
	readyWaiting, _, _ = svc.store.GetWaitingCallByID(ctx, readyWaiting.ID)
	if readyWaiting.Status != agentdto.WaitingCallStatusReady {
		t.Fatalf("ready 等待不应被过期覆盖: %+v", readyWaiting)
	}
	readyRun, _, _ := svc.store.GetRun(ctx, "run-ready-1")
	if agentservice.IsTerminalStatus(readyRun.Status) {
		t.Fatalf("ready 等待的 Run 不应被过期取消: %+v", readyRun)
	}
	if len(media.requests) != 0 || canvas.applyCount() != 0 {
		t.Fatalf("回答/过期不得创建付费任务或写画布: media=%d canvas=%d", len(media.requests), canvas.applyCount())
	}
}

func TestExpiredApprovalWaitingCannotAuthorizeAfterExpiry(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	svc.closed.Store(true)
	ctx := context.Background()
	insertActiveRun(t, svc, nil)
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-approval-expire", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"待批节点","content":"正文","sourceNodeIds":[]}`),
	})
	if err != nil || resp.Details["code"] != "waiting_approval" {
		t.Fatalf("审批等待创建失败: %+v err=%v", resp, err)
	}
	cards, err := svc.ListActions(ctx, "u1", "p1", "c1")
	if err != nil || len(cards) != 1 {
		t.Fatalf("审批卡读取失败: %+v err=%v", cards, err)
	}
	card := cards[0]
	if err := svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).
		Updates(map[string]any{"status": agentdto.RunStatusWaitingApproval, "lease_owner": "", "lease_expires_at": nil}).Error; err != nil {
		t.Fatal(err)
	}
	past := time.Now().UTC().Add(-time.Minute)
	if err := svc.store.DB().Model(&agentmodel.Approval{}).Where("id = ?", card.Approval.ID).
		Updates(map[string]any{"expires_at": past}).Error; err != nil {
		t.Fatal(err)
	}
	waiting, found, err := svc.store.GetWaitingCallByApproval(ctx, card.Approval.ID)
	if err != nil || !found || waiting == nil {
		t.Fatalf("审批等待缺失: %+v found=%v err=%v", waiting, found, err)
	}
	if err := svc.store.DB().Model(&agentmodel.WaitingCall{}).Where("id = ?", waiting.ID).
		Update("expires_at", past).Error; err != nil {
		t.Fatal(err)
	}
	svc.reconcileWaitingAfterAnswer(ctx)
	run, _, _ := svc.store.GetRun(ctx, testRunID)
	if run.Status != agentdto.RunStatusCancelled {
		t.Fatalf("过期审批等待应取消 Run: %+v", run)
	}
	expiredCard, err := svc.store.ActionCards(ctx, "u1", "p1", "c1", card.Approval.ID)
	if err != nil || len(expiredCard) != 1 || expiredCard[0].Approval.State != "expired" {
		t.Fatalf("审批卡应同事务过期: %+v err=%v", expiredCard, err)
	}
	if _, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: card.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: card.Intent.Version, Digest: card.Intent.Digest, Decision: "approved", Key: "late-approve",
	}); err == nil {
		// 幂等重放已过期审批可以返回当前卡；但绝对不能执行写入或创建任务。
		latest, _ := svc.store.ActionCards(ctx, "u1", "p1", "c1", card.Approval.ID)
		if len(latest) != 1 || latest[0].Approval.State != "expired" || latest[0].Attempt.State == "completed" {
			t.Fatalf("过期后迟到的批准不得生效: %+v", latest)
		}
	}
	if canvas.applyCount() != 0 || len(media.requests) != 0 {
		t.Fatalf("过期审批不得写画布或创建任务: canvas=%d media=%d", canvas.applyCount(), len(media.requests))
	}
}
