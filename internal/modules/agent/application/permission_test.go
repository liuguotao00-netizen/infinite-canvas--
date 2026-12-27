package application

import (
	"encoding/json"
	"testing"

	"mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/shared/agentbudget"
)

func TestSessionPermissionBothRuntimes(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, s := newTestService(t, ports)
	insertActiveRun(t, s, nil)
	ctx := t.Context()
	scope := dto.SessionPermission{ProjectID: "p1", ConversationID: "c1"}
	current, e := s.SessionAccess(ctx, "u1", scope, false)
	if e != nil || current.Mode != "request_approval" {
		t.Fatal(current, e)
	}
	change := func(mode string) {
		current.Mode = mode
		current, e = s.SessionAccess(ctx, "u1", current, true)
		if e != nil {
			t.Fatal(e)
		}
	}
	callCreate := func(id string) dto.BridgeToolResponse {
		v, e := s.HandleTool(ctx, testFence(testRunID), dto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: id, Name: "create_text_node", Arguments: json.RawMessage(`{"title":"test","content":"text","sourceNodeIds":[]}`)})
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	callDelete := func(id string) dto.BridgeToolResponse {
		v, e := s.HandleTool(ctx, testFence(testRunID), dto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: id, Name: "delete_node", Arguments: json.RawMessage(`{"nodeId":"n1"}`)})
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	// 审批模式（默认）：画布写入与付费生成均需确认。
	if callCreate("first").Details["code"] != "waiting_approval" || callCreate("second").Details["code"] != "approval_deferred" {
		t.Fatal("审批模式未等待用户确认")
	}
	_ = callDelete
	change("read_only")
	if callCreate("third").Details["code"] != "read_only" {
		t.Fatal("只读绕过")
	}
	in := dto.PlatformCall{ProjectID: "p1", ConversationID: "c1", Execution: "turn", CallID: "call", Name: "generate_image", Args: map[string]any{"prompt": "test", "sourceNodeIds": []any{}}, Budget: 1}
	if _, err := s.StagePlatformCall(ctx, "u1", in); err == nil {
		t.Fatal("外部 Agent 只读绕过")
	}
	// 默认模式：付费媒体生成一步产出单张 pending 审批卡，不得自动扣费。
	change("request_approval")
	if _, err := s.StagePlatformCall(ctx, "u1", in); err != nil {
		t.Fatal(err)
	}
	if len(media.requests) != 0 {
		t.Fatalf("默认模式不得自动付款: media=%d", len(media.requests))
	}
	cards, e := s.ListActions(ctx, "u1", "p1", "c1")
	if e != nil || cards[0].Intent.Stage != "media" || cards[0].Approval.State != "pending" {
		t.Fatal(cards, e)
	}
	// 全自动模式：超预算退回审批；权限版本变化要求重新确认，使用独立会话验证预算内自动完成。
	change("auto")
	overBudget := dto.PlatformCall{ProjectID: "p1", ConversationID: "c1", Execution: "turn", CallID: "call-over", Name: "generate_image", Args: map[string]any{"prompt": "over", "sourceNodeIds": []any{}}, Budget: 0.05}
	overCard, err := s.StagePlatformCall(ctx, "u1", overBudget)
	if err != nil || overCard.Approval.State != "pending" || len(media.requests) != 0 {
		t.Fatalf("超预算必须降级为审批: %+v media=%d err=%v", overCard, len(media.requests), err)
	}
	autoScope := dto.SessionPermission{ProjectID: "p1", ConversationID: "c-auto", Mode: "auto", MaxCreditsMicrocredits: 1_000_000}
	if _, err := s.SessionAccess(ctx, "u1", autoScope, true); err != nil {
		t.Fatal(err)
	}
	inBudget := dto.PlatformCall{ProjectID: "p1", ConversationID: "c-auto", Execution: "turn-auto", CallID: "call-auto", Name: "generate_image", Args: map[string]any{"prompt": "auto-ok", "sourceNodeIds": []any{}}, Budget: 1}
	autoCard, err := s.StagePlatformCall(ctx, "u1", inBudget)
	if err != nil || autoCard.Attempt.State != "completed" || len(media.requests) != 1 || canvas.applyCount() == 0 {
		t.Fatalf("预算内应自动完成建节点与提交: %+v media=%d err=%v", autoCard, len(media.requests), err)
	}
}

func TestSessionPermissionBudgetValidationAndVersionCAS(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, s := newTestService(t, ports)
	ctx := t.Context()
	scope := dto.SessionPermission{ProjectID: "p1", ConversationID: "c-budget-api"}
	current, err := s.SessionAccess(ctx, "u1", scope, false)
	if err != nil || current.Mode != "request_approval" || current.MaxCreditsMicrocredits != agentbudget.DefaultMaxCreditsMicrocredits || current.MaxGenerationTasks != 0 || current.MaxVideoSeconds != 0 || current.Version != 0 {
		t.Fatalf("默认权限/预算异常: %+v err=%v", current, err)
	}
	current.Mode = "auto"
	current.MaxCreditsMicrocredits = 2_000_000
	current.MaxGenerationTasks = 5
	current.MaxVideoSeconds = 20
	saved, err := s.SessionAccess(ctx, "u1", current, true)
	if err != nil || saved.Version != 1 || saved.MaxCreditsMicrocredits != 2_000_000 || saved.MaxGenerationTasks != 5 || saved.MaxVideoSeconds != 20 || saved.Mode != "auto" {
		t.Fatalf("显式保存会话预算失败: %+v err=%v", saved, err)
	}
	reloaded, err := s.SessionAccess(ctx, "u1", scope, false)
	if err != nil || reloaded.MaxGenerationTasks != 5 || reloaded.MaxVideoSeconds != 20 || reloaded.Version != saved.Version {
		t.Fatalf("会话任务/视频上限未持久化: %+v err=%v", reloaded, err)
	}
	if _, err := s.SessionAccess(ctx, "u1", current, true); err == nil {
		t.Fatal("旧版本保存必须冲突")
	}
	// 非只读模式下积分上限为 0 必须拒绝（不再以 0 代表退回审批）。
	for _, mode := range []string{"auto", "request_approval"} {
		zeroCredits := saved
		zeroCredits.Mode = mode
		zeroCredits.MaxCreditsMicrocredits = 0
		if _, err := s.SessionAccess(ctx, "u1", zeroCredits, true); err == nil {
			t.Fatalf("mode=%s 下 maxCreditsMicrocredits=0 必须拒绝", mode)
		}
	}
	// 仅 read_only 模式允许积分上限为 0（不消费）。
	readOnlyZero := saved
	readOnlyZero.Mode = "read_only"
	readOnlyZero.MaxCreditsMicrocredits = 0
	savedReadOnly, err := s.SessionAccess(ctx, "u1", readOnlyZero, true)
	if err != nil || savedReadOnly.Mode != "read_only" || savedReadOnly.MaxCreditsMicrocredits != 0 {
		t.Fatalf("read_only 模式应允许 0 积分上限: saved=%+v err=%v", savedReadOnly, err)
	}
	// 切回 auto 并恢复正积分上限，继续验证越界拒绝。
	restore := savedReadOnly
	restore.Mode = "auto"
	restore.MaxCreditsMicrocredits = 2_000_000
	saved, err = s.SessionAccess(ctx, "u1", restore, true)
	if err != nil {
		t.Fatalf("恢复正预算失败: %v", err)
	}
	negative := saved
	negative.Version = saved.Version
	negative.MaxCreditsMicrocredits = -1
	if _, err := s.SessionAccess(ctx, "u1", negative, true); err == nil {
		t.Fatal("负预算必须拒绝")
	}
	tooHigh := saved
	tooHigh.MaxCreditsMicrocredits = agentservice.MaxSessionBudgetMicrocredits + 1
	if _, err := s.SessionAccess(ctx, "u1", tooHigh, true); err == nil {
		t.Fatal("超过上限的会话预算必须拒绝")
	}
	for name, mutate := range map[string]func(*dto.SessionPermission){
		"negative-tasks": func(p *dto.SessionPermission) { p.MaxGenerationTasks = -1 },
		"too-high-tasks": func(p *dto.SessionPermission) { p.MaxGenerationTasks = agentservice.MaxSessionGenerationTasks + 1 },
		"negative-video": func(p *dto.SessionPermission) { p.MaxVideoSeconds = -1 },
		"too-high-video": func(p *dto.SessionPermission) { p.MaxVideoSeconds = agentservice.MaxSessionVideoSeconds + 1 },
	} {
		invalid := saved
		invalid.Version = saved.Version
		mutate(&invalid)
		if _, err := s.SessionAccess(ctx, "u1", invalid, true); err == nil {
			t.Fatalf("%s 必须拒绝", name)
		}
	}
	if after, err := s.SessionAccess(ctx, "u1", scope, false); err != nil || after.Version != saved.Version || after.MaxCreditsMicrocredits != 2_000_000 || after.MaxGenerationTasks != 5 || after.MaxVideoSeconds != 20 {
		t.Fatalf("非法请求不得改变预算或版本: %+v err=%v", after, err)
	}
}
