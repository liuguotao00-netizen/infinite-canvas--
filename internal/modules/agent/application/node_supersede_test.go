package application

import (
	"context"
	"encoding/json"
	"mfncanvas/internal/modules/agent/application/payment"
	"testing"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
)

func TestManualNodeSubmitSupersedesPendingMediaApproval(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	addImageNode(canvas)
	insertActiveRun(t, svc, nil)
	ctx := t.Context()
	card := proposeMediaCard(t, svc)
	waiting, found, err := svc.store.GetWaitingCallByApproval(ctx, card.Approval.ID)
	if err != nil || !found || waiting == nil {
		t.Fatalf("等待审批记录缺失: %+v err=%v", waiting, err)
	}
	// 模拟原进程收尾停驻在等待审批。
	if err := svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id=?", testRunID).Updates(map[string]any{
		"status": dto.RunStatusWaitingApproval, "lease_owner": "", "lease_expires_at": nil,
		"waiting_call_id": waiting.ID,
	}).Error; err != nil {
		t.Fatal(err)
	}
	svc.closed.Store(true) // 测试只验证持久化让位与投影，不启动新进程。

	var waitingIDs []string
	err = svc.store.Transaction(ctx, func(tx *repository.Store) error {
		ids, hookErr := svc.SupersedeMediaForNodeInTx(ctx, tx.DB(), NodeSupersedeScope{
			UserID: "u1", ProjectID: "p1", NodeID: "img1", TaskID: "user-task-1", TaskType: "canvas_image", TaskSource: "canvas",
		})
		waitingIDs = ids
		return hookErr
	})
	if err != nil || len(waitingIDs) != 1 || len(media.requests) != 0 {
		t.Fatalf("让位事务失败: err=%v ids=%v media=%d", err, waitingIDs, len(media.requests))
	}
	sub, unsub := svc.Broker().Subscribe(testRunID)
	defer unsub()
	NewNodeSupersede(svc.store.DB(), svc.Broker(), nil, nil).ProjectWaitingReady(ctx, waitingIDs)
	select {
	case <-sub:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("共享 EventBroker 未即时唤醒 SSE 订阅者")
	}

	rows, err := svc.store.ActionCards(ctx, "u1", "p1", "c1", card.Approval.ID)
	if err != nil || len(rows) != 1 || rows[0].Approval.State != "superseded_by_node" || rows[0].Attempt.State != "closed" {
		t.Fatalf("审批未关闭为让位: %+v err=%v", rows, err)
	}
	call, found, err := svc.store.GetToolCall(ctx, testRunID, "media-call")
	if err != nil || !found || call.Status != dto.ToolStatusDeferred {
		t.Fatalf("工具未投影为非错误 deferred: %+v found=%v err=%v", call, found, err)
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(call.ResultJSON), &result); err != nil || result["code"] != dto.ToolDeferredSupersededByNode || result["userTaskId"] != "user-task-1" || result["deferred"] != true || result["ok"] == true {
		t.Fatalf("deferred 结果错误: %s err=%v", call.ResultJSON, err)
	}
	deferredEvents := findEventPayload(t, svc, testRunID, dto.EventToolDeferred)
	if len(deferredEvents) != 1 || deferredEvents[0]["code"] != dto.ToolDeferredSupersededByNode || deferredEvents[0]["userTaskId"] != "user-task-1" || deferredEvents[0]["requiredAction"] != dto.RequiredActionResend {
		t.Fatalf("tool_deferred 事件错误: %+v", deferredEvents)
	}
	run, _, _ := svc.store.GetRun(ctx, testRunID)
	if run.Status != dto.RunStatusQueued || run.WaitingCallID != waiting.ID {
		t.Fatalf("等待 Run 未被唤醒为 queued: %+v", run)
	}
	// 旧审批决定不能再执行或消费授权，用户手动任务不受影响。
	_, decideErr := svc.DecideAction(ctx, "u1", dto.ActionDecision{
		ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID, Version: card.Intent.Version,
		Digest: card.Intent.Digest, Key: "late-approve", Decision: "approved",
	})
	if decideErr != nil {
		t.Fatalf("让位后的迟到决定应幂等返回当前状态: %v", decideErr)
	}
	txCtx := ctx
	txErr := svc.store.Transaction(txCtx, func(tx *repository.Store) error {
		return tx.ConsumePayment(txCtx, tx.DB(), card)
	})
	if txErr == nil || len(media.requests) != 0 {
		t.Fatalf("让位后仍可消费旧授权: err=%v media=%d", txErr, len(media.requests))
	}
}

func TestManualNodeSubmitRejectsAgentClaimedAttempt(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	addImageNode(canvas)
	insertActiveRun(t, svc, nil)
	ctx := t.Context()
	card := proposeMediaCard(t, svc)
	if err := svc.store.DB().Model(&agentmodel.Approval{}).Where("id=?", card.Approval.ID).Update("state", "approved").Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.store.DB().Model(&agentmodel.ExecutionAttempt{}).Where("intent_id=?", card.Intent.ID).Update("state", "claimed").Error; err != nil {
		t.Fatal(err)
	}
	err := svc.store.Transaction(ctx, func(tx *repository.Store) error {
		_, hookErr := svc.SupersedeMediaForNodeInTx(ctx, tx.DB(), NodeSupersedeScope{
			UserID: "u1", ProjectID: "p1", NodeID: "img1", TaskID: "user-task-2", TaskType: "canvas_image",
		})
		return hookErr
	})
	if err == nil {
		t.Fatal("Agent 正在提交/核对时手动任务必须被准入拒绝")
	}
	var run *dto.AgentRun
	run, _, _ = svc.store.GetRun(ctx, testRunID)
	if run == nil {
		t.Fatal("run 不应被影响")
	}
	rows, _ := svc.store.ActionCards(ctx, "u1", "p1", "c1", card.Approval.ID)
	if len(rows) != 1 || rows[0].Approval.State != "approved" || rows[0].Attempt.State != "claimed" {
		t.Fatalf("占用中的审批不应被改写: %+v", rows)
	}
}

func TestCodexWaitingApprovalClaimShowsSupersededByNode(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	addImageNode(canvas)
	ctx := t.Context()
	card, err := svc.StagePlatformCall(ctx, "u1", dto.PlatformCall{
		ProjectID: "p1", ConversationID: "c1", Execution: "exec-node-takeover", CallID: "call-node-takeover",
		Name: "generate_image", Args: map[string]any{"nodeId": "img1", "prompt": "海报", "sourceNodeIds": []any{}},
	})
	if err != nil || card.Approval.State != "pending" {
		t.Fatalf("stage media approval failed: %+v err=%v", card, err)
	}
	waiting, found, err := svc.store.GetWaitingCallByApproval(ctx, card.Approval.ID)
	if err != nil || !found || waiting.Runtime != "external" {
		t.Fatalf("codex waiting missing: %+v found=%v err=%v", waiting, found, err)
	}
	var ids []string
	if err := svc.store.Transaction(ctx, func(tx *repository.Store) error {
		var supersedeErr error
		ids, supersedeErr = svc.SupersedeMediaForNodeInTx(ctx, tx.DB(), NodeSupersedeScope{
			UserID: "u1", ProjectID: "p1", NodeID: "img1", TaskID: "user-task-codex", TaskType: "canvas_image",
		})
		return supersedeErr
	}); err != nil || len(ids) != 0 {
		t.Fatalf("codex supersede unexpected: ids=%v err=%v", ids, err)
	}
	claimed, err := svc.ResumeWorkWaiting(ctx, "u1", dto.WorkResumeRequest{
		Project: "p1", Conversation: "c1", WaitingCallID: waiting.ID, Action: "claim",
	})
	if err != nil || claimed.Waiting == nil || claimed.Waiting.Resume == nil || claimed.Waiting.Resume.Approval == nil {
		t.Fatalf("codex claim resume failed: %+v err=%v", claimed, err)
	}
	approval := claimed.Waiting.Resume.Approval
	if approval.Decision != dto.ToolDeferredSupersededByNode || approval.Executed || approval.UserTaskID != "user-task-codex" || approval.NodeID != "img1" {
		t.Fatalf("codex 恢复载荷未携带让位事实: %+v", approval)
	}
}

func TestManualNodeSubmitAllowsWhenUnconfirmedAttemptTaskAlreadyFailed(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	addImageNode(canvas)
	insertActiveRun(t, svc, nil)
	ctx := t.Context()
	card := proposeMediaCard(t, svc)
	if err := svc.store.DB().Model(&agentmodel.Approval{}).Where("id=?", card.Approval.ID).Update("state", "approved").Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.store.DB().Model(&agentmodel.ExecutionAttempt{}).Where("intent_id=?", card.Intent.ID).Updates(map[string]any{
		"state":   "unconfirmed",
		"receipt": `{"taskId":"task-429-failed","status":"loading","inProgress":true}`,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 1) 关联任务仍在运行时，仍必须返回 node_agent_busy 阻止重复建单。
	runningErr := svc.store.Transaction(ctx, func(tx *repository.Store) error {
		_, hookErr := svc.SupersedeMediaForNodeInTx(ctx, tx.DB(), NodeSupersedeScope{
			UserID: "u1", ProjectID: "p1", NodeID: "img1", TaskID: "user-retry-1", TaskType: "canvas_image",
			TaskStatusInTx: func(_ context.Context, _ *gorm.DB, _, taskID string) (string, bool, error) {
				return "running", taskID == "task-429-failed", nil
			},
		})
		return hookErr
	})
	if runningErr == nil {
		t.Fatal("关联任务仍在运行时必须拦截重复提交")
	}

	// 2) 关联任务已进入终态 failed 时，必须自动收敛 attempt 并放行手动重试。
	if err := svc.store.Transaction(ctx, func(tx *repository.Store) error {
		_, hookErr := svc.SupersedeMediaForNodeInTx(ctx, tx.DB(), NodeSupersedeScope{
			UserID: "u1", ProjectID: "p1", NodeID: "img1", TaskID: "user-retry-2", TaskType: "canvas_image",
			TaskStatusInTx: func(_ context.Context, _ *gorm.DB, _, taskID string) (string, bool, error) {
				return "failed", taskID == "task-429-failed", nil
			},
		})
		return hookErr
	}); err != nil {
		t.Fatalf("关联任务已 failed 时不应再报 node_agent_busy: %v", err)
	}
	rows, _ := svc.store.ActionCards(ctx, "u1", "p1", "c1", card.Approval.ID)
	if len(rows) != 1 || rows[0].Attempt.State != "failed" {
		t.Fatalf("终态失败任务的 unconfirmed 尝试应被收敛为 failed: %+v", rows)
	}
}

func TestPersistDeliverySettlesUnconfirmedWhenOwnershipChangedAndUpstreamTerminal(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	addImageNode(canvas)
	insertActiveRun(t, svc, nil)
	ctx := t.Context()
	card := proposeMediaCard(t, svc)
	if err := svc.store.DB().Model(&agentmodel.Approval{}).Where("id=?", card.Approval.ID).Update("state", "approved").Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.store.DB().Model(&agentmodel.ExecutionAttempt{}).Where("intent_id=?", card.Intent.ID).Update("state", "unconfirmed").Error; err != nil {
		t.Fatal(err)
	}
	loaded, err := svc.store.ActionCards(ctx, "u1", "p1", "c1", card.Approval.ID)
	if err != nil || len(loaded) != 1 {
		t.Fatalf("load action card failed: %v", err)
	}
	if err := svc.paymentSvc.PersistDelivery(ctx, loaded[0], map[string]any{
		"ok":             false,
		"code":           "ownership_changed",
		"upstreamStatus": "failed",
		"taskId":         "task-429-failed",
	}, payment.Command{}); err != nil {
		t.Fatalf("persistDelivery failed: %v", err)
	}
	after, _ := svc.store.ActionCards(ctx, "u1", "p1", "c1", card.Approval.ID)
	if len(after) != 1 || after[0].Attempt.State != "failed" {
		t.Fatalf("ownership_changed + failed 上游任务应收敛为 failed，避免永久卡在 unconfirmed: %+v", after)
	}
}
