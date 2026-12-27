package application

import (
	"strings"
	"testing"

	"mfncanvas/internal/modules/agent/dto"
)

func TestCodexSinglePayment(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := t.Context()
	in := dto.PlatformCall{ProjectID: "p1", ConversationID: "c1", Execution: "turn", CallID: "call", Name: "generate_image", Args: map[string]any{"prompt": "test", "sourceNodeIds": []any{}}, Budget: 1}
	c, e := svc.StagePlatformCall(ctx, "u1", in)
	if e != nil || c.Intent.Stage != "media" || canvas.applyCount() != 0 {
		t.Fatalf("单卡媒体预览: %+v %v", c, e)
	}
	again, e := svc.StagePlatformCall(ctx, "u1", in)
	if e != nil || again.Intent.ID != c.Intent.ID {
		t.Fatal("调用重放错误")
	}
	if len(media.requests) != 0 {
		t.Fatal("批准付款前提交了任务")
	}
	d := dto.ActionDecision{ProjectID: "p1", ConversationID: "c1", ApprovalID: c.Approval.ID, Version: 1, Digest: c.Intent.Digest, Key: c.Approval.ID, Decision: "approved"}
	for range 2 {
		done, e := svc.DecideAction(ctx, "u1", d)
		if e != nil || done.Attempt.State != "completed" {
			t.Fatalf("批准失败: %+v %v", done, e)
		}
	}
	if len(media.requests) != 1 || media.requests[0].Price == nil || media.requests[0].Price.Amount != 120000 {
		t.Fatalf("授权与实际调用不匹配: media=%d", len(media.requests))
	}
}

func TestPlatformCallIdempotencyScopeReadOnlyAndQueryValidation(t *testing.T) {
	ports, _, _, _, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := t.Context()
	in := dto.PlatformCall{
		ProjectID: "p1", ConversationID: "c1", Execution: "exec-a", CallID: "shared-call",
		Name: "create_text_node", Args: map[string]any{"title": "草稿", "content": "正文", "sourceNodeIds": []any{}},
	}
	card, err := svc.StagePlatformCall(ctx, "u1", in)
	if err != nil || card.Approval.State != "pending" || card.Intent.CallID != "shared-call" {
		t.Fatalf("stage failed: %+v err=%v", card, err)
	}
	again, err := svc.StagePlatformCall(ctx, "u1", in)
	if err != nil || again.Intent.ID != card.Intent.ID || again.Approval.ID != card.Approval.ID {
		t.Fatalf("同键同参应幂等返回原审批: %+v err=%v", again, err)
	}
	changed := in
	changed.Args = map[string]any{"title": "另一个标题", "content": "正文", "sourceNodeIds": []any{}}
	if _, err := svc.StagePlatformCall(ctx, "u1", changed); err == nil {
		t.Fatal("同键异参必须拒绝")
	}
	otherExecution := in
	otherExecution.Execution = "exec-b"
	otherCard, err := svc.StagePlatformCall(ctx, "u1", otherExecution)
	if err != nil || otherCard.Intent.ID == card.Intent.ID {
		t.Fatalf("不同执行作用域应隔离同名调用: %+v err=%v", otherCard, err)
	}
	// 已有待审批时，新写调用返回 approval_deferred。
	deferred := in
	deferred.CallID = "next-write"
	if _, err := svc.StagePlatformCall(ctx, "u1", deferred); err == nil || err.Error() != "approval_deferred" {
		t.Fatalf("待审批期间新写调用应返回 approval_deferred: %v", err)
	}
	// 未知字段/非法参数走统一校验错误。
	if _, err := svc.StagePlatformCall(ctx, "u1", dto.PlatformCall{
		ProjectID: "p1", ConversationID: "c1", Execution: "exec-a", CallID: "bad-args",
		Name: "create_text_node", Args: map[string]any{"title": "x", "unknown": true},
	}); err == nil || !strings.Contains(err.Error(), "不支持的参数") {
		t.Fatalf("无效参数应明确拒绝: %v", err)
	}
	if _, err := svc.StagePlatformCall(ctx, "u1", dto.PlatformCall{
		ProjectID: "p1", ConversationID: "c1", Execution: "exec-a", CallID: "not-write",
		Name: "get_node", Args: map[string]any{"nodeId": "n1"},
	}); err == nil {
		t.Fatal("只读工具不能走平台写入审批")
	}

	// 只读查询复用同一参数校验与运行条件检查。
	if result, err := svc.QueryPlatformTool(ctx, "u1", dto.PlatformQuery{
		ProjectID: "p1", ConversationID: "c1", Execution: "mcp-exec", CallID: "q-1", Name: "get_node", Args: map[string]any{"nodeId": "n1"},
	}); err != nil || result["ok"] != true {
		t.Fatalf("query failed: %+v err=%v", result, err)
	}
	if _, err := svc.QueryPlatformTool(ctx, "u1", dto.PlatformQuery{
		ProjectID: "p1", ConversationID: "c1", Execution: "mcp-exec", CallID: "q-2", Name: "get_node", Args: map[string]any{"nodeId": "n1", "extra": true},
	}); err == nil {
		t.Fatal("查询工具未知字段应拒绝")
	}
	if _, err := svc.QueryPlatformTool(ctx, "u1", dto.PlatformQuery{
		ProjectID: "p1", ConversationID: "c1", Execution: "mcp-exec", CallID: "q-3", Name: "get_node", Args: map[string]any{},
	}); err == nil {
		t.Fatal("查询工具缺必填参数应拒绝")
	}

	// 只读会话允许查询，但拒绝平台写入与付费。
	if _, err := svc.SessionAccess(ctx, "u1", dto.SessionPermission{ProjectID: "p1", ConversationID: "c1", Mode: "read_only"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StagePlatformCall(ctx, "u1", dto.PlatformCall{
		ProjectID: "p1", ConversationID: "c1", Execution: "exec-c", CallID: "readonly-write",
		Name: "create_text_node", Args: map[string]any{"title": "草稿", "content": "正文", "sourceNodeIds": []any{}},
	}); err == nil {
		t.Fatal("只读会话不得创建平台写入审批")
	}
	if _, err := svc.QueryPlatformTool(ctx, "u1", dto.PlatformQuery{
		ProjectID: "p1", ConversationID: "c1", Execution: "mcp-exec", CallID: "q-4", Name: "get_node", Args: map[string]any{"nodeId": "n1"},
	}); err != nil {
		t.Fatalf("只读会话仍可查询: %v", err)
	}
	if len(media.requests) != 0 {
		t.Fatalf("平台调用不得创建付费任务: %d", len(media.requests))
	}
}
