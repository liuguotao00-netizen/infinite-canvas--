package application

import (
	"context"
	"encoding/json"
	"mfncanvas/internal/modules/agent/dto"
	"sync"
	"testing"
)

func TestActionDecisionConcurrencyAndScope(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	db, svc := newTestService(t, ports)
	dbSQL, _ := db.DB()
	dbSQL.SetMaxOpenConns(1)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	propose := func(id string) dto.ActionDecision {
		t.Helper()
		out, err := svc.HandleTool(ctx, testFence(testRunID), dto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: id, Name: "create_text_node", Arguments: json.RawMessage(`{"title":"草稿","content":"正文","sourceNodeIds":[]}`)})
		if err != nil || out.Details["code"] != "waiting_approval" {
			t.Fatalf("预览错误: %+v %v", out, err)
		}
		cards, e := svc.ListActions(ctx, "u1", "p1", "c1")
		if e != nil || len(cards) == 0 {
			t.Fatal(e)
		}
		c := cards[0]
		return dto.ActionDecision{ApprovalID: c.Approval.ID, Version: 1, Digest: c.Intent.Digest, ProjectID: "p1", ConversationID: "c1", Key: "k-" + id, Decision: "approved"}
	}
	d := propose("one")
	if canvas.applyCount() != 0 {
		t.Fatal("未审批先写入")
	}
	if _, e := svc.DecideAction(ctx, "other", d); e == nil {
		t.Fatal("跨账号审批")
	}
	invalid := d
	invalid.Digest = "tampered"
	if _, e := svc.DecideAction(ctx, "u1", invalid); e == nil {
		t.Fatal("摘要篡改")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = svc.DecideAction(ctx, "u1", d) }()
	}
	wg.Wait()
	if canvas.applyCount() != 1 {
		t.Fatalf("实际写入次数 %d", canvas.applyCount())
	}
	card, e := svc.DecideAction(ctx, "u1", d)
	if e != nil || card.Attempt.State != "completed" {
		t.Fatalf("重放结果: %+v %v", card, e)
	}
	reject := propose("two")
	reject.Decision = "rejected"
	card, e = svc.DecideAction(ctx, "u1", reject)
	if e != nil || card.Attempt.State != "closed" || canvas.applyCount() != 1 {
		t.Fatalf("拒绝仍执行: %+v %v", card, e)
	}
	stale := propose("stale")
	canvas.mu.Lock()
	canvas.project.Revision++
	canvas.mu.Unlock()
	card, e = svc.DecideAction(ctx, "u1", stale)
	if e != nil || card.Attempt.State != "completed" || canvas.applyCount() != 2 {
		t.Fatalf("无关 revision 变化不应阻止无目标创建审批: %+v %v apply=%d", card, e, canvas.applyCount())
	}
	// 目标字段已被修改时必须失效，要求重新预览。
	if _, err := svc.HandleTool(ctx, testFence(testRunID), dto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: "edit-stale", Name: "update_node", Arguments: json.RawMessage(`{"nodeId":"n1","title":"待确认标题"}`)}); err != nil {
		t.Fatal(err)
	}
	cards, _ := svc.ListActions(ctx, "u1", "p1", "c1")
	var editCard dto.ActionCard
	for _, c := range cards {
		if c.Intent.CallID == "edit-stale" {
			editCard = c
			break
		}
	}
	canvas.mu.Lock()
	for _, node := range canvas.project.Nodes {
		if node["id"] == "n1" {
			node["title"] = "用户刚改过"
		}
	}
	canvas.mu.Unlock()
	editDecision := dto.ActionDecision{ApprovalID: editCard.Approval.ID, Version: 1, Digest: editCard.Intent.Digest, ProjectID: "p1", ConversationID: "c1", Key: "edit-stale", Decision: "approved"}
	card, e = svc.DecideAction(ctx, "u1", editDecision)
	if e != nil || card.Approval.State != "invalidated" || canvas.applyCount() != 2 {
		t.Fatalf("目标字段变化应使审批失效: %+v %v", card, e)
	}
}
