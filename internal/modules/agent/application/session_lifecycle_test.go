package application

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentservice "mfncanvas/internal/modules/agent/service"
)

func TestCreateRunRestoresConversationStateAndDropsStaleRefsAndApprovals(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	svc.closed.Store(true)
	ctx := context.Background()

	first, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ConversationID: "c1", ProjectID: "p1", Prompt: "第一轮", IdempotencyKey: "idem-turn-1",
		ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200, MaxSteps: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	run1, _, _ := svc.store.GetRun(ctx, first.Run.ID)
	state1, _ := parseRunState(run1.StateJSON)
	state1.AgentState["phase"] = "video"
	state1.AgentState["brief"] = "上一轮摘要"
	state1.AgentState["approvedPlan"] = "先出分镜，再生成视频"
	state1.AgentState["approvedNodeIds"] = []any{"v1", "gone-node"}
	state1.AgentState["referenceNodeIds"] = []any{"n1", "n1", "gone-ref"}
	state1.AgentState["targetDurationSeconds"] = 12.0
	// 旧批准类字段即使出现在历史状态里也绝不能被跨轮复制为授权。
	state1.AgentState["approvals"] = "approved"
	state1.AgentState["authorized"] = true
	state1.FinalText = "上一轮完成摘要"
	if err := svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id = ?", run1.ID).
		Updates(map[string]any{"state_json": encodeRunState(state1), "status": agentdto.RunStatusCompleted}).Error; err != nil {
		t.Fatal(err)
	}

	second, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ConversationID: "c1", ProjectID: "p1", Prompt: "继续上一轮", IdempotencyKey: "idem-turn-2",
		ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200, MaxSteps: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	run2, _, _ := svc.store.GetRun(ctx, second.Run.ID)
	state2, _ := parseRunState(run2.StateJSON)
	if state2.AgentState["phase"] != "video" || state2.AgentState["brief"] != "上一轮摘要" ||
		state2.AgentState["approvedPlan"] != "先出分镜，再生成视频" {
		t.Fatalf("跨轮未恢复 phase/摘要/计划: %+v", state2.AgentState)
	}
	if duration, ok := state2.AgentState["targetDurationSeconds"].(float64); !ok || duration != 12 {
		t.Fatalf("跨轮未恢复目标时长: %+v", state2.AgentState["targetDurationSeconds"])
	}
	approved := previousStringList(state2.AgentState["approvedNodeIds"])
	references := previousStringList(state2.AgentState["referenceNodeIds"])
	if len(approved) != 1 || approved[0] != "v1" || len(references) != 1 || references[0] != "n1" {
		t.Fatalf("跨轮引用未过滤失效节点: approved=%v references=%v", approved, references)
	}
	for _, forbidden := range []string{"approvals", "authorized"} {
		if _, exists := state2.AgentState[forbidden]; exists {
			t.Fatalf("跨轮不得复用旧批准字段 %s: %+v", forbidden, state2.AgentState)
		}
	}
}

func TestCreateRunRestoresPhasePlanAndRefsFromWorkRecordWhenRunStateEmpty(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	svc.closed.Store(true)
	ctx := context.Background()
	now := time.Now().UTC()
	work := agentdto.WorkSnapshot{
		Version: 1, Since: now,
		Steps: []agentdto.WorkProgress{{
			StepVersion: 1,
			WorkStep: agentdto.WorkStep{
				ID: "step-video", Title: "生成首镜视频", Stage: "media", Tool: "generate_video",
				Inputs: []string{"n1", "missing-input"},
			},
		}},
	}
	if ok, err := svc.store.SaveWork(ctx, "u1", "p1", "c-work", work); err != nil || !ok {
		t.Fatalf("save work: ok=%v err=%v", ok, err)
	}
	created, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ConversationID: "c-work", ProjectID: "p1", Prompt: "继续", IdempotencyKey: "idem-work-restore",
		ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200, MaxSteps: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	run, _, _ := svc.store.GetRun(ctx, created.Run.ID)
	state, _ := parseRunState(run.StateJSON)
	if state.AgentState["phase"] != "video" {
		t.Fatalf("工作记录未恢复阶段: %+v", state.AgentState)
	}
	if plan := stringValue(state.AgentState["approvedPlan"]); !strings.Contains(plan, "生成首镜视频") {
		t.Fatalf("工作记录未恢复计划: %+v", state.AgentState)
	}
	refs := previousStringList(state.AgentState["referenceNodeIds"])
	if len(refs) != 1 || refs[0] != "n1" {
		t.Fatalf("工作记录引用未恢复或未过滤: %v", refs)
	}
	if brief := stringValue(state.AgentState["brief"]); !strings.Contains(brief, "测试画布") {
		t.Fatalf("无历史摘要时应从当前画布事实恢复摘要: %q", brief)
	}
}

func TestModelStepRefreshesPromptAndSkillsAfterSetAgentState(t *testing.T) {
	ports, modelStep, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		state, _ := parseRunState(run.StateJSON)
		state.Prompt = "继续处理当前画面"
		state.AgentState["phase"] = "script"
		run.StateJSON = encodeRunState(state)
	})
	ctx := context.Background()
	resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID, SystemPrompt: "启动提示",
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"继续处理当前画面"}`)},
	})
	if err != nil || resp.ErrorCode != "" {
		t.Fatalf("first model step failed: %+v err=%v", resp, err)
	}
	toolResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-state-video", Name: "set_agent_state",
		Arguments: json.RawMessage(`{"phase":"video","brief":"新的视频摘要"}`),
	})
	if err != nil || toolResp.Details["ok"] != true {
		t.Fatalf("set_agent_state failed: %+v err=%v", toolResp, err)
	}
	resp, err = svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID, SystemPrompt: "启动提示",
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"继续处理当前画面"}`)},
	})
	if err != nil || resp.ErrorCode != "" {
		t.Fatalf("second model step failed: %+v err=%v", resp, err)
	}
	calls := modelStep.snapshot()
	if len(calls) != 2 {
		t.Fatalf("model calls=%d", len(calls))
	}
	const scriptSkillMarker = "只在用户明确表达写作、改写、捕获、拆镜头或分析意图时执行"
	const videoSkillMarker = "使用当前全局视频模型（或通过 list_models 显式选择的视频模型）和 generate_video 完成"
	if !strings.Contains(calls[0].SystemPrompt, scriptSkillMarker) {
		t.Fatalf("首步应按 script 阶段加载剧本 Skill: %.300s", calls[0].SystemPrompt)
	}
	secondPrompt := calls[1].SystemPrompt
	if !strings.Contains(secondPrompt, videoSkillMarker) || strings.Contains(secondPrompt, scriptSkillMarker) {
		t.Fatalf("set_agent_state 后下一步未刷新 Skill 路由: %.500s", secondPrompt)
	}
	if !strings.Contains(secondPrompt, `"brief":"新的视频摘要"`) || !strings.Contains(secondPrompt, `"phase":"video"`) {
		t.Fatalf("下一步系统提示未包含最新 agentState: %.500s", secondPrompt)
	}
	run, _, _ := svc.store.GetRun(ctx, testRunID)
	state, _ := parseRunState(run.StateJSON)
	if len(state.SystemPromptSections) == 0 {
		t.Fatal("刷新后的系统提示分段未持久化")
	}
}

func TestModelStepZeroMaxStepsMeansUnlimitedUpToHardCap(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	// maxSteps=0 表示不限制步数（不再在 50 步截断）：第 50 步仍可正常执行。
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.MaxSteps = 0
		state, _ := parseRunState(run.StateJSON)
		state.Step = 50
		run.StateJSON = encodeRunState(state)
	})
	resp51, err := svc.HandleModel(context.Background(), testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID,
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"继续"}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp51.ErrorCode != "" {
		t.Fatalf("maxSteps=0 不应在 50 步被误截断: %+v", resp51)
	}
	// 达到系统防死循环安全硬上限 MaxAllowedSteps(9999) 时停止。
	run, _, _ := svc.store.GetRun(context.Background(), testRunID)
	state, _ := parseRunState(run.StateJSON)
	state.Step = agentservice.MaxAllowedSteps
	state.InFlightStep = 0
	if err := svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id = ?", testRunID).Update("state_json", encodeRunState(state)).Error; err != nil {
		t.Fatal(err)
	}
	respCap, err := svc.HandleModel(context.Background(), testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
	if err != nil {
		t.Fatal(err)
	}
	if respCap.ErrorCode != "step_limit_exceeded" {
		t.Fatalf("达到安全硬上限 %d 必须拦截: %+v", agentservice.MaxAllowedSteps, respCap)
	}
}

func TestNewRunDoesNotReusePreviousRunApproval(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	svc.closed.Store(true)
	ctx := context.Background()
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.ID = "run-old-approval"
		run.IdempotencyKey = "idem-old-approval"
	})
	resp, err := svc.HandleTool(ctx, testFence("run-old-approval"), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: "run-old-approval", CallID: "old-write", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"旧节点","content":"旧正文","sourceNodeIds":[]}`),
	})
	if err != nil || resp.Details["code"] != "waiting_approval" {
		t.Fatalf("旧 Run 写入应等待审批: %+v err=%v", resp, err)
	}
	cards, err := svc.ListActions(ctx, "u1", "p1", "c1")
	if err != nil || len(cards) != 1 {
		t.Fatalf("读取旧审批卡失败: %+v err=%v", cards, err)
	}
	oldCard := cards[0]
	if err := svc.store.DB().Model(&agentmodel.AgentRun{}).Where("id = ?", "run-old-approval").
		Updates(map[string]any{"status": agentdto.RunStatusWaitingApproval, "lease_owner": "", "lease_expires_at": nil}).Error; err != nil {
		t.Fatal(err)
	}
	approved, err := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ApprovalID: oldCard.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: oldCard.Intent.Version, Digest: oldCard.Intent.Digest, Decision: "approved", Key: "approve-old",
	})
	if err != nil || approved.Approval.State != "approved" || canvas.applyCount() != 1 {
		t.Fatalf("旧审批执行失败: %+v err=%v apply=%d", approved, err, canvas.applyCount())
	}

	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.ID = "run-new-approval"
		run.IdempotencyKey = "idem-new-approval"
	})
	resp, err = svc.HandleTool(ctx, testFence("run-new-approval"), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: "run-new-approval", CallID: "new-write", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"新节点","content":"新正文","sourceNodeIds":[]}`),
	})
	if err != nil || resp.Details["code"] != "waiting_approval" || resp.Details["approvalId"] == "" || resp.Details["approvalId"] == oldCard.Approval.ID {
		t.Fatalf("新 Run 必须重新请求审批: resp=%+v err=%v", resp, err)
	}
	if canvas.applyCount() != 1 {
		t.Fatalf("新 Run 未批准前不得执行画布写入: apply=%d", canvas.applyCount())
	}
	newCards, err := svc.ListActions(ctx, "u1", "p1", "c1")
	if err != nil {
		t.Fatal(err)
	}
	pendingForNew := false
	for _, card := range newCards {
		if card.Intent.RunID == "run-new-approval" && card.Approval.State == "pending" && card.Approval.ID != oldCard.Approval.ID {
			pendingForNew = true
		}
	}
	if !pendingForNew {
		t.Fatalf("新 Run 缺少独立待审批卡: %+v", newCards)
	}
}
