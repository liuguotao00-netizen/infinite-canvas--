package application

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
)

func addImageNode(canvas *fakeCanvas) {
	canvas.mu.Lock()
	defer canvas.mu.Unlock()
	canvas.project.Nodes = append(canvas.project.Nodes, map[string]any{
		"id": "img1", "type": "image", "title": "图片", "position": map[string]any{"x": 0, "y": 0},
		"width": 420.0, "height": 420.0, "metadata": map[string]any{"content": "", "status": "idle"},
	})
}

func proposeMediaCard(t *testing.T, svc *Service) dto.ActionCard {
	t.Helper()
	ctx := t.Context()
	resp, err := svc.HandleTool(ctx, testFence(testRunID), dto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: "media-call", Name: "generate_image",
		Arguments: json.RawMessage(`{"nodeId":"img1","prompt":"海报","sourceNodeIds":[]}`)})
	if err != nil || resp.Details["code"] != "waiting_approval" || resp.Details["approvalId"] == "" {
		t.Fatalf("媒体预审批失败: %+v err=%v", resp, err)
	}
	rows, err := svc.ListActions(ctx, "u1", "p1", "c1")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Intent.Stage == "media" && row.Intent.Tool == "generate_image" {
			return row
		}
	}
	t.Fatalf("未找到媒体审批卡: %+v", rows)
	return dto.ActionCard{}
}

func TestGovernanceLeaseLossCannotResumeOrCompleteWaitingRun(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := t.Context()
	resp, err := svc.HandleTool(ctx, testFence(testRunID), dto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: "lease-form", Name: "present_choices",
		Arguments: json.RawMessage(`{"workVersion":0,"fields":[{"id":"a","label":"A","kind":"text"}]}`)})
	if err != nil || resp.Details["waitingCallId"] == "" {
		t.Fatalf("等待调用创建失败: %+v err=%v", resp, err)
	}
	// 模拟租约已经被新实例接管（owner-2 / epoch 2）。
	now := time.Now().UTC()
	future := now.Add(time.Minute)
	if err := svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id=?", testRunID).Updates(map[string]any{
		"status": dto.RunStatusRunning, "lease_owner": "owner-2", "lease_epoch": 2, "lease_expires_at": future, "revision": gorm.Expr("revision + 1"),
	}).Error; err != nil {
		t.Fatal(err)
	}
	work, err := svc.ConversationWork(ctx, "u1", dto.WorkRequest{Project: "p1", Conversation: "c1"}, "read")
	if err != nil || work.Form == nil {
		t.Fatalf("读取表单失败: %+v err=%v", work, err)
	}
	// Run 仍 active，回答只把 waiting call 置 ready；随后由当前租约 epoch=2 领取恢复权。
	if _, err := svc.ConversationWork(ctx, "u1", dto.WorkRequest{Project: "p1", Conversation: "c1", Version: work.Version, WaitingCallID: work.Waiting.ID, FormID: work.Form.ID, FormVersion: work.Form.Version,
		Answers: map[string]json.RawMessage{"a": json.RawMessage(`"x"`)}}, "answer"); err != nil {
		t.Fatal(err)
	}
	call, found, err := svc.store.GetWaitingCallByForm(ctx, "u1", "p1", "c1", work.Form.ID)
	if err != nil || !found || call.Status != dto.WaitingCallStatusReady {
		t.Fatalf("等待调用状态异常: %+v err=%v", call, err)
	}
	if ok, err := svc.store.ClaimWaitingCallResume(ctx, call.ID, work.Form.ID, work.Form.Version, 2, now); err != nil || !ok {
		t.Fatalf("新租约领取恢复失败: %v", err)
	}
	// 失租的旧执行者不得写终态或标记 resumed。
	if err := svc.completeRun(testRunID, "owner-1", 1); !errors.Is(err, ErrStaleLease) && err == nil {
		t.Fatalf("旧租约不应完成: %v", err)
	}
	call, _, _ = svc.store.GetWaitingCallByForm(ctx, "u1", "p1", "c1", work.Form.ID)
	run, _, _ := svc.store.GetRun(ctx, testRunID)
	if call.Status != dto.WaitingCallStatusResuming || call.ResumeEpoch != 2 || run.Status != dto.RunStatusRunning {
		t.Fatalf("失租写入生效: call=%+v run=%+v", call, run)
	}
	// 按新协议：只有带阶段标识的快照（注入）与后续模型步记录（消费）齐备后才能收尾。
	if ok, err := svc.store.MarkWaitingCallInjected(ctx, call.ID, work.Form.ID, work.Form.Version, 2, 1, now); err != nil || !ok {
		t.Fatalf("注入证据写入失败: ok=%v err=%v", ok, err)
	}
	if ok, err := svc.store.MarkWaitingCallConsumed(ctx, call.ID, work.Form.ID, work.Form.Version, 2, now); err != nil || !ok {
		t.Fatalf("消费证据写入失败: ok=%v err=%v", ok, err)
	}
	if err := svc.completeRun(testRunID, "owner-2", 2); err != nil {
		t.Fatalf("有效租约完成失败: %v", err)
	}
	call, _, _ = svc.store.GetWaitingCallByForm(ctx, "u1", "p1", "c1", work.Form.ID)
	run, _, _ = svc.store.GetRun(ctx, testRunID)
	if call.Status != dto.WaitingCallStatusResumed || run.Status != dto.RunStatusCompleted {
		t.Fatalf("有效租约未收尾: call=%+v run=%+v", call, run)
	}
}

func TestGovernanceCancelPermissionAndUnknownSubmitMatrix(t *testing.T) {
	t.Run("permission tightened before approval invalidates and blocks consume", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		addImageNode(canvas)
		insertActiveRun(t, svc, nil)
		card := proposeMediaCard(t, svc)
		access, err := svc.SessionAccess(t.Context(), "u1", dto.SessionPermission{ProjectID: "p1", ConversationID: "c1"}, false)
		if err != nil {
			t.Fatal(err)
		}
		access.Mode = "read_only"
		if _, err := svc.SessionAccess(t.Context(), "u1", access, true); err != nil {
			t.Fatal(err)
		}
		done, err := svc.DecideAction(t.Context(), "u1", dto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID, Version: card.Intent.Version, Digest: card.Intent.Digest,
			Key: "approve-after-tighten", Decision: "approved",
		})
		if err != nil {
			t.Fatal(err)
		}
		if done.Approval.State != "invalidated" && done.Approval.State != "closed" && done.Attempt.State != "closed" {
			t.Fatalf("权限收紧后审批未失效: %+v", done)
		}
		if len(media.requests) != 0 {
			t.Fatal("权限收紧后仍提交付费任务")
		}
		// 即使绕过审批状态直接尝试消费也已关闭的授权，也必须失败。
		txErr := svc.store.Transaction(t.Context(), func(tx *repository.Store) error {
			return tx.ConsumePayment(t.Context(), tx.DB(), card)
		})
		if txErr == nil {
			t.Fatal("只读/版本变化后仍可消费旧授权")
		}
		if len(media.requests) != 0 {
			t.Fatal("消费授权失败后仍出现任务")
		}
	})
	t.Run("permission version change after approval blocks ConsumePayment", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		addImageNode(canvas)
		insertActiveRun(t, svc, nil)
		card := proposeMediaCard(t, svc)
		if err := svc.store.DecideAction(t.Context(), "u1", dto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID, Version: card.Intent.Version, Digest: card.Intent.Digest,
			Key: "approve-before-tighten", Decision: "approved",
		}, "approved", time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		access, _ := svc.SessionAccess(t.Context(), "u1", dto.SessionPermission{ProjectID: "p1", ConversationID: "c1"}, false)
		access.Mode = "read_only"
		if _, err := svc.SessionAccess(t.Context(), "u1", access, true); err != nil {
			t.Fatal(err)
		}
		txErr := svc.store.Transaction(t.Context(), func(tx *repository.Store) error {
			return tx.ConsumePayment(t.Context(), tx.DB(), card)
		})
		if txErr == nil || len(media.requests) != 0 {
			t.Fatalf("权限版本变化后仍消费旧授权: err=%v media=%d", txErr, len(media.requests))
		}
	})
	t.Run("cancel after approval invalidates execution without new task", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		addImageNode(canvas)
		insertActiveRun(t, svc, nil)
		card := proposeMediaCard(t, svc)
		if err := svc.store.DecideAction(t.Context(), "u1", dto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID, Version: card.Intent.Version, Digest: card.Intent.Digest,
			Key: "approve-before-cancel", Decision: "approved",
		}, "approved", time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CancelRun(t.Context(), "u1", testRunID); err != nil {
			t.Fatal(err)
		}
		done, err := svc.DecideAction(t.Context(), "u1", dto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID, Version: card.Intent.Version, Digest: card.Intent.Digest,
			Key: "approve-before-cancel", Decision: "approved",
		})
		if err != nil {
			t.Fatal(err)
		}
		if done.Attempt.State == "completed" || len(media.requests) != 0 {
			t.Fatalf("取消后仍执行任务: %+v media=%d", done, len(media.requests))
		}
		txErr := svc.store.Transaction(t.Context(), func(tx *repository.Store) error {
			return tx.ConsumePayment(t.Context(), tx.DB(), card)
		})
		if txErr == nil || len(media.requests) != 0 {
			t.Fatalf("取消后仍可消费授权: err=%v", txErr)
		}
	})
	t.Run("unknown submit reconciles original task without second paid submission", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		addImageNode(canvas)
		insertActiveRun(t, svc, nil)
		card := proposeMediaCard(t, svc)
		media.taskErr = errors.New("上游超时，提交结果未知")
		done, err := svc.DecideAction(t.Context(), "u1", dto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID, Version: card.Intent.Version, Digest: card.Intent.Digest,
			Key: "unknown-submit", Decision: "approved",
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(media.requests) != 1 || done.Attempt.State != "unconfirmed" {
			t.Fatalf("未知提交应保留待核对且只提交一次: attempt=%s requests=%d", done.Attempt.State, len(media.requests))
		}
		// 核对只查询原任务并补写，不再次创建付费任务、不再次消费授权。
		media.taskErr = nil
		obs, err := svc.DecideAction(t.Context(), "u1", dto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID, Version: card.Intent.Version, Digest: card.Intent.Digest,
			Key: "observe-unknown", Decision: "observe",
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(media.requests) != 1 || obs.Attempt.State != "completed" {
			t.Fatalf("核对补写错误: state=%s requests=%d err=%v", obs.Attempt.State, len(media.requests), err)
		}
	})
}
