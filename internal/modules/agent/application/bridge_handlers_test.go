package application

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

func newTestPorts() (Ports, *fakeModelStep, *fakeCatalog, *fakeCanvas, *fakeMedia, *fakeSkills) {
	modelStep := &fakeModelStep{}
	catalog := &fakeCatalog{}
	canvas := newFakeCanvas()
	media := &fakeMedia{}
	skills := &fakeSkills{files: map[string]string{
		"skill-1:SKILL.md": "# 测试 Skill 主手册",
		"skill-1:ref.md":   "skill-file-content",
	}}
	return Ports{
		Execution: ExecutionPorts{ModelStep: modelStep, Skills: skills},
		Workspace: WorkspacePorts{Canvas: canvas, Video: &fakeVideoAnalysis{}},
		Media:     MediaPorts{Catalog: catalog, Media: media, Usage: &fakeTurnUsage{}},
	}, modelStep, catalog, canvas, media, skills
}

func TestHandleModelRetryThinkingFallbackAndRouteSwitch(t *testing.T) {
	ports, modelStep, catalog, _, _, _ := newTestPorts()
	catalog.resolve = func(selection agentdto.ModelSelection, exclude []string) (agentdto.ResolvedModelInfo, error) {
		info := defaultResolvedModel(selection)
		if len(exclude) > 0 {
			info.RouteID = "route-2"
		}
		return info, nil
	}
	attempt := 0
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(kind, delta string)) (agentdto.ModelStepResult, error) {
		attempt++
		if attempt == 1 {
			return agentdto.ModelStepResult{ErrorCode: "step_timeout", Error: "单步模型调用超时", Retryable: true}, nil
		}
		return agentdto.ModelStepResult{Text: "回答内容", TaskID: "task-1", TaskFacts: map[string]any{"diagnosticId": "diag-1"}}, nil
	}
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID, ThinkingLevel: "high",
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"读取画布"}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.ErrorCode != "" || resp.Text != "回答内容" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if resp.ThinkingLevel != "off" || resp.RouteID != "route-2" {
		t.Fatalf("retry should use downgraded thinking on alternate route: %+v", resp)
	}
	calls := modelStep.snapshot()
	if len(calls) != 2 {
		t.Fatalf("expected 2 attempts, got %d", len(calls))
	}
	if calls[0].ThinkingLevel != "high" || calls[1].ThinkingLevel != "off" {
		t.Fatalf("thinking levels wrong: %s -> %s", calls[0].ThinkingLevel, calls[1].ThinkingLevel)
	}
	if calls[0].Step != 1 || calls[1].Step != 1 || calls[0].IdempotencyKey == calls[1].IdempotencyKey {
		t.Fatalf("idempotency/step contract wrong: %+v / %+v", calls[0], calls[1])
	}
	if calls[1].Model.RouteID != "route-2" {
		t.Fatalf("second attempt should route to route-2: %+v", calls[1].Model)
	}
	events := eventsForRun(t, svc, testRunID)
	kinds := map[string]int{}
	for _, event := range events {
		kinds[event.Kind]++
	}
	for _, required := range []string{"thinking_adjusted", "model_retry", "route_changed", "task_facts"} {
		if kinds[required] == 0 {
			t.Fatalf("missing event %s in %v", required, kinds)
		}
	}

	// 下一步恢复正常思考深度（单次降级不会覆盖用户选择）。
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(kind, delta string)) (agentdto.ModelStepResult, error) {
		return agentdto.ModelStepResult{Text: "第二步", TaskID: "task-2"}, nil
	}
	next, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID, Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"继续"}`)}})
	if err != nil || next.ErrorCode != "" || next.Text != "第二步" {
		t.Fatalf("next step failed: %+v err=%v", next, err)
	}
	allCalls := modelStep.snapshot()
	last := allCalls[len(allCalls)-1]
	if last.Step != 2 || last.ThinkingLevel != "high" {
		t.Fatalf("next step should restore user thinking level and increment step: %+v", last)
	}
}

func TestHandleModelEmptyOutputSingleFallbackRestores(t *testing.T) {
	ports, modelStep, _, _, _, _ := newTestPorts()
	attempt := 0
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(kind, delta string)) (agentdto.ModelStepResult, error) {
		attempt++
		if attempt == 1 {
			return agentdto.ModelStepResult{ErrorCode: "empty_output", Error: "模型没有返回内容", Retryable: true}, nil
		}
		return agentdto.ModelStepResult{Text: "成功"}, nil
	}
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
	if err != nil || resp.Text != "成功" {
		t.Fatalf("retry failed: %+v %v", resp, err)
	}
	calls := modelStep.snapshot()
	if len(calls) != 2 || calls[0].ThinkingLevel != "high" || calls[1].ThinkingLevel != "off" {
		t.Fatalf("expected high->off retry, got %+v", calls)
	}
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(kind, delta string)) (agentdto.ModelStepResult, error) {
		return agentdto.ModelStepResult{Text: "再次成功"}, nil
	}
	if _, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID}); err != nil {
		t.Fatal(err)
	}
	calls = modelStep.snapshot()
	if calls[len(calls)-1].ThinkingLevel != "high" {
		t.Fatalf("subsequent step must restore high, got %s", calls[len(calls)-1].ThinkingLevel)
	}
}

func TestHandleModelStepLimitAndClosedRun(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.MaxSteps = 1
		state, _ := parseRunState(run.StateJSON)
		state.Step = 1
		run.StateJSON = encodeRunState(state)
	})
	resp, err := svc.HandleModel(context.Background(), testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
	if err != nil || resp.ErrorCode != "step_limit_exceeded" {
		t.Fatalf("expected step_limit_exceeded, got %+v err=%v", resp, err)
	}
	resp, err = svc.HandleModel(context.Background(), testFence("missing-run"), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: "missing-run"})
	if err == nil && resp.ErrorCode == "" {
		t.Fatal("missing run should return error")
	}
}

func mustToolDetails(t *testing.T, response agentdto.BridgeToolResponse) map[string]any {
	t.Helper()
	if response.Details == nil {
		t.Fatalf("missing tool details: %+v", response)
	}
	return response.Details
}

func findEventPayload(t *testing.T, svc *Service, runID, kind string) []map[string]any {
	t.Helper()
	var payloads []map[string]any
	for _, event := range eventsForRun(t, svc, runID) {
		if event.Kind != kind {
			continue
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(event.PayloadJSON), &payload); err != nil {
			t.Fatalf("bad event payload %s: %v", event.PayloadJSON, err)
		}
		payloads = append(payloads, payload)
	}
	return payloads
}

func TestHandleToolCanvasWriteReplayPresentChoicesAndBudget(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.MaxGenerationTasks = 1
	})
	ctx := context.Background()

	// 白名单与参数校验。
	bad, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: "bad-1", Name: "hack_tool", Arguments: json.RawMessage(`{}`)})
	if err != nil || bad.Details["code"] != "unsupported_tool" {
		t.Fatalf("unsupported tool should be rejected: %+v %v", bad, err)
	}
	invalid, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: "bad-2", Name: "get_node", Arguments: json.RawMessage(`{}`)})
	if err != nil || invalid.Details["code"] != "invalid_arguments" {
		t.Fatalf("invalid args should be rejected: %+v %v", invalid, err)
	}

	// 创建文本节点：返回真实节点与 revision，事件落库。
	createResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-create",
		Name: "create_text_node", Arguments: json.RawMessage(`{"title":"镜头1","content":"画面描述","sourceNodeIds":["n1"]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if createResp.Details["code"] != "waiting_approval" || canvas.applyCount() != 0 || !createResp.Terminate {
		t.Fatalf("批准前不得写入: %+v", createResp)
	}
	cards, err := svc.ListActions(ctx, "u1", "p1", "c1")
	if err != nil || len(cards) != 1 {
		t.Fatalf("审批读取: %+v %v", cards, err)
	}
	card := cards[0]
	var preview frozenCanvas
	if err := json.Unmarshal([]byte(card.Intent.Command), &preview); err != nil {
		t.Fatal(err)
	}
	details := preview.Result
	if details["nodeId"] == "" || len(preview.Operations) != 2 {
		t.Fatalf("操作预览不完整: %+v", preview)
	}
	decision := agentdto.ActionDecision{ApprovalID: card.Approval.ID, ProjectID: "p1", ConversationID: "c1", Version: card.Intent.Version, Digest: card.Intent.Digest, Decision: "approved", Key: "decision-1"}
	for range 2 {
		done, e := svc.DecideAction(ctx, "u1", decision)
		if e != nil || done.Attempt.State != "completed" {
			t.Fatalf("批准: %+v %v", done, e)
		}
	}
	appliesBefore := canvas.applyCount()
	if appliesBefore != 1 {
		t.Fatalf("expected one canvas apply, got %d", appliesBefore)
	}
	ops := canvas.allOps()
	if len(ops) < 2 || ops[0]["type"] != "create_node" || ops[1]["type"] != "create_connection" {
		t.Fatalf("unexpected ops: %+v", ops)
	}
	// 等待契约：tool_pending(code=waiting_approval) + waiting_call，不得再产生旧 waiting_approval 事件 kind。
	if len(findEventPayload(t, svc, testRunID, "waiting_approval")) != 0 {
		t.Fatal("不得再产生旧 waiting_approval 事件")
	}
	pendingEvents := findEventPayload(t, svc, testRunID, "tool_pending")
	waitingPending := 0
	for _, payload := range pendingEvents {
		if payload["callId"] == "call-create" && payload["code"] == "needs_review" {
			t.Fatalf("审批等待不得被待核对事件覆盖: %+v", payload)
		}
		if payload["callId"] == "call-create" && payload["code"] == "waiting_approval" && payload["approvalId"] != "" {
			waitingPending++
		}
	}
	if waitingPending != 1 {
		t.Fatalf("审批等待 pending 事件缺失或重复: %+v", pendingEvents)
	}
	if createResp.Details["waitingCallId"] == "" || createResp.Details["approvalId"] == "" {
		t.Fatalf("审批等待回执缺少关联标识: %+v", createResp.Details)
	}
	waitingCallEvents := findEventPayload(t, svc, testRunID, "waiting_call")
	if len(waitingCallEvents) != 1 || waitingCallEvents[0]["callId"] != "call-create" || waitingCallEvents[0]["status"] != "waiting" {
		t.Fatalf("审批等待事件缺失: %+v", waitingCallEvents)
	}
	canvasChangedEvents := findEventPayload(t, svc, testRunID, "canvas_changed")
	if len(canvasChangedEvents) != 1 {
		t.Fatal("批准后缺少画布事件")
	}
	changed := canvasChangedEvents[0]
	if changed["baseRevision"] != float64(1) || changed["revision"] != float64(2) || changed["mutationId"] == "" {
		t.Fatalf("canvas_changed 缺少可应用版本/回执身份: %+v", changed)
	}
	changedOperations, ok := changed["operations"].([]any)
	if !ok || len(changedOperations) != len(preview.Operations) {
		t.Fatalf("canvas_changed 缺少完整已提交 operations: %+v", changed["operations"])
	}
	// 相同 callId 幂等 replay，不重复写画布。
	replayResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-create",
		Name: "create_text_node", Arguments: json.RawMessage(`{"title":"镜头1","content":"画面描述","sourceNodeIds":["n1"]}`),
	})
	if err != nil || replayResp.Details["nodeId"] != details["nodeId"] || canvas.applyCount() != appliesBefore {
		t.Fatalf("replay should return stored result without re-executing: apply=%d resp=%+v err=%v", canvas.applyCount(), replayResp.Details, err)
	}

	// present_choices 创建等待表单并停驻本轮，不产出旧 choices 事件。
	choiceArguments := `{"workVersion":0,"fields":[{"id":"choice","label":"选哪个？","kind":"single","options":["A","B"]}]}`
	choiceResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-choice", Name: "present_choices",
		Arguments: json.RawMessage(choiceArguments),
	})
	if err != nil || !choiceResp.Terminate || choiceResp.Details["code"] != agentdto.ToolPendingWaitingInput || choiceResp.Details["waitingCallId"] == "" || choiceResp.Details["formId"] == "" || choiceResp.Details["workVersion"] == nil {
		t.Fatalf("present_choices failed: %+v err=%v", choiceResp, err)
	}
	if len(findEventPayload(t, svc, testRunID, "choices")) != 0 {
		t.Fatal("旧 choices 事件不得再产生")
	}
	work, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: "c1"}, "read")
	if err != nil || work.Form == nil || work.Form.State != "waiting_input" || work.Waiting == nil || work.Waiting.Status != agentdto.WaitingCallStatusWaiting {
		t.Fatalf("present_choices 应登记工作表单与等待调用: %+v err=%v", work, err)
	}
	conflict, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: "call-choice", Name: "present_choices", Arguments: json.RawMessage(`{}`)})
	if err != nil || conflict.Details["code"] != "idempotency_key_conflict" || conflict.Terminate {
		t.Fatalf("changed arguments replayed: %+v %v", conflict, err)
	}
	choiceReplay, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-choice", Name: "present_choices", Arguments: json.RawMessage(choiceArguments),
	})
	if err != nil || !choiceReplay.Terminate || choiceReplay.Details["waitingCallId"] != choiceResp.Details["waitingCallId"] {
		t.Fatalf("present_choices replay should reuse waiting receipt: %+v %v", choiceReplay, err)
	}

	// 媒体生成：创建节点 + 提交任务 + 终态回写；预算拒绝第二次提交。
	mediaResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-media", Name: "generate_image",
		Arguments: json.RawMessage(`{"prompt":"一只猫","sourceNodeIds":[]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if mediaResp.Details["code"] != "waiting_approval" || len(media.requests) != 0 || canvas.applyCount() != appliesBefore {
		t.Fatalf("预览产生副作用: %+v", mediaResp)
	}
	if mediaResp.Details["waitingCallId"] == "" || mediaResp.Details["approvalId"] == "" || !mediaResp.Terminate {
		t.Fatalf("媒体审批等待回执不完整: %+v", mediaResp)
	}
	for _, payload := range findEventPayload(t, svc, testRunID, "tool_pending") {
		if payload["callId"] == "call-media" && payload["code"] == "needs_review" {
			t.Fatalf("媒体审批等待不得被待核对事件覆盖: %+v", payload)
		}
	}
	mediaDetails := approveStage(t, svc, "media")
	if mediaDetails["ok"] != true || mediaDetails["submitted"] != true || mediaDetails["storageKey"] != "sk-media" {
		t.Fatalf("generate_image failed: %+v", mediaDetails)
	}
	if len(media.requests) != 1 || media.requests[0].TaskType != "canvas_image" || media.requests[0].Selection.ChannelID != "ch-1" {
		t.Fatalf("media task request wrong: %+v", media.requests)
	}
	if canvas.applyCount() < 3 {
		t.Fatalf("media flow should create node, taskId patch and result writeback, applies=%d", canvas.applyCount())
	}
	// 结果回写 patch 包含 storageKey/content/status success。
	foundWriteback := false
	for _, op := range canvas.allOps() {
		if op["type"] != "patch_node" {
			continue
		}
		if patch, ok := op["patch"].(map[string]any); ok {
			if patch["metadata.storageKey"] == "sk-media" && patch["metadata.status"] == "success" {
				foundWriteback = true
			}
		}
	}
	if !foundWriteback {
		t.Fatal("media result writeback patch missing")
	}
	// 同一工具调用内多次画布写入必须使用不同幂等键，否则 taskId/成功结果会被首条回执吞掉。
	seenMutations := map[string]bool{}
	for _, id := range canvas.mutations {
		if seenMutations[id] {
			t.Fatalf("duplicate canvas mutation id used within one tool call: %s", id)
		}
		seenMutations[id] = true
	}
	canvas.mu.Lock()
	finalNode := testFindNode(canvas.project.Nodes, stringValue(mediaDetails["nodeId"]))
	var finalMetadata map[string]any
	if finalNode != nil {
		finalMetadata, _ = finalNode["metadata"].(map[string]any)
	}
	canvas.mu.Unlock()
	if finalMetadata == nil || finalMetadata["status"] != "success" || finalMetadata["taskId"] == "" || finalMetadata["storageKey"] != "sk-media" {
		t.Fatalf("final media node state not persisted: %+v", finalMetadata)
	}
	budgetResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-media-2", Name: "generate_image",
		Arguments: json.RawMessage(`{"prompt":"第二只猫","sourceNodeIds":[]}`),
	})
	if err != nil || budgetResp.Details["ok"] != false || budgetResp.Details["code"] != "generation_budget_exceeded" || len(media.requests) != 1 {
		t.Fatalf("budget limit should reject without submitting: %+v media=%d err=%v", budgetResp.Details, len(media.requests), err)
	}
}

func TestHandleToolAutoGenerateOffAndReadOnlySkillFile(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		state, _ := parseRunState(run.StateJSON)
		state.SkillPool = []agentdto.SkillCatalogEntry{{
			ID:          "skill-1",
			Source:      "system",
			Name:        "分镜设计技能",
			Description: "用于制作电影感分镜与镜头拆解",
			FilePaths:   []string{"ref.md"},
		}}
		run.StateJSON = encodeRunState(state)
	})
	ctx := context.Background()
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "media-off", Name: "generate_image",
		Arguments: json.RawMessage(`{"prompt":"猫","sourceNodeIds":[]}`),
	})
	if err != nil || resp.Details["code"] != "waiting_approval" || canvas.applyCount() != 0 || len(media.requests) != 0 {
		t.Fatalf("付费媒体生成必须先申请确认: %+v", resp)
	}
	searchResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "skill-search", Name: "skill_search",
		Arguments: json.RawMessage(`{"query":"分镜"}`),
	})
	if err != nil || searchResp.Details["ok"] != true || searchResp.Details["total"] != float64(1) {
		t.Fatalf("skill_search failed: %+v err=%v", searchResp.Details, err)
	}
	defaultDocResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "skill-main", Name: "read_skill_file",
		Arguments: json.RawMessage(`{"skillId":"skill-1"}`),
	})
	if err != nil || defaultDocResp.Details["ok"] != true || defaultDocResp.Details["path"] != "SKILL.md" || defaultDocResp.Details["content"] != "# 测试 Skill 主手册" {
		t.Fatalf("read_skill_file default SKILL.md failed: %+v err=%v", defaultDocResp.Details, err)
	}
	skillResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "skill-file", Name: "read_skill_file",
		Arguments: json.RawMessage(`{"skillId":"skill-1","path":"ref.md"}`),
	})
	if err != nil || skillResp.Details["ok"] != true || skillResp.Details["content"] != "skill-file-content" {
		t.Fatalf("read_skill_file failed: %+v err=%v", skillResp.Details, err)
	}
	notActive, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "skill-file-2", Name: "read_skill_file",
		Arguments: json.RawMessage(`{"skillId":"other","path":"ref.md"}`),
	})
	if err != nil || notActive.Details["code"] != "skill_not_available" {
		t.Fatalf("unavailable skill file should be rejected: %+v err=%v", notActive.Details, err)
	}
}

func TestHandleToolGenerateImageReusesExistingNode(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	canvas.mu.Lock()
	canvas.project.Nodes = append(canvas.project.Nodes, map[string]any{
		"id": "image-reuse-1", "type": "image", "title": "中国美女人像",
		"position": map[string]any{"x": 0, "y": 0}, "width": 420.0, "height": 236.0,
		"metadata": map[string]any{"content": "", "prompt": "旧提示词", "status": "error", "errorDetails": "上次失败", "taskId": "old-task"},
	})
	canvas.mu.Unlock()
	ctx := context.Background()
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-media-reuse", Name: "generate_image",
		Arguments: json.RawMessage(`{"nodeId":"image-reuse-1","prompt":"新提示词","sourceNodeIds":[]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Details["code"] != "waiting_approval" || len(media.requests) != 0 {
		t.Fatal("已有节点需要独立授权")
	}
	details := approveStage(t, svc, "media")
	if details["ok"] != true || details["submitted"] != true || details["reused"] != true || details["nodeId"] != "image-reuse-1" {
		t.Fatalf("reuse generate_image failed: %+v", details)
	}
	if len(media.requests) != 1 || media.requests[0].NodeID != "image-reuse-1" || media.requests[0].Prompt != "新提示词" {
		t.Fatalf("media request should target reused node: %+v", media.requests)
	}
	canvas.mu.Lock()
	imageNodes := 0
	for _, node := range canvas.project.Nodes {
		if stringValue(node["id"]) == "image-reuse-1" {
			imageNodes++
		}
	}
	reused := testFindNode(canvas.project.Nodes, "image-reuse-1")
	var metadata map[string]any
	if reused != nil {
		metadata, _ = reused["metadata"].(map[string]any)
	}
	canvas.mu.Unlock()
	if imageNodes != 1 {
		t.Fatalf("reuse must not create duplicate node, count=%d", imageNodes)
	}
	if metadata == nil || metadata["status"] != "success" || metadata["prompt"] != "新提示词" || metadata["taskId"] != "task-media-1" || metadata["storageKey"] != "sk-media" || metadata["errorDetails"] != nil {
		t.Fatalf("reused node final metadata wrong: %+v", metadata)
	}

	// 已成功节点再次被提交时返回已有结果，不重复调用上游。
	completedResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "call-media-reuse-again", Name: "generate_image",
		Arguments: json.RawMessage(`{"nodeId":"image-reuse-1","prompt":"新提示词","sourceNodeIds":[]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	completed := mustToolDetails(t, completedResp)
	if completed["ok"] != true || completed["submitted"] != false || completed["completed"] != true || completed["reused"] != true {
		t.Fatalf("completed node should not resubmit: %+v", completed)
	}
	if len(media.requests) != 1 {
		t.Fatalf("completed node must not call media upstream again: %d", len(media.requests))
	}
}

func TestHandleEventStreamingSessionSnapshotAndUnknown(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	deltaCh, unsubDelta := svc.Broker().SubscribeDelta(testRunID)
	defer unsubDelta()
	send := func(event string) error {
		return svc.HandleEvent(ctx, testFence(testRunID), agentdto.BridgeEventRequest{ProtocolVersion: 1, RunID: testRunID, Event: json.RawMessage(event)})
	}
	if err := send(`{"type":"message_start","message":{"role":"assistant"}}`); err != nil {
		t.Fatal(err)
	}
	if err := send(`{"type":"message_update","assistantMessageEvent":{"type":"thinking_delta","delta":"先思考"}}`); err != nil {
		t.Fatal(err)
	}
	if err := send(`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"你好"}}`); err != nil {
		t.Fatal(err)
	}
	if err := send(`{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"你好"},{"type":"thinking","thinking":"先思考"}]}}`); err != nil {
		t.Fatal(err)
	}
	if err := send(`{"type":"context_usage","schemaVersion":1,"scope":"session","state":"available","source":"pi_estimate","tokens":123,"contextWindow":128000}`); err != nil {
		t.Fatal(err)
	}
	if err := send(`{"type":"session_snapshot","sessionJsonl":"{\"type\":\"session\",\"version\":3}\n"}`); err != nil {
		t.Fatal(err)
	}
	if err := send(`{"type":"unknown_future_event","foo":"bar"}`); err != nil {
		t.Fatal(err)
	}
	// 临时流式增量走内存 EventBroker 直推，不落 PG 事件表。
	var gotReasoning, gotText []string
	for len(deltaCh) > 0 {
		d := <-deltaCh
		if d.Kind == "reasoning" {
			gotReasoning = append(gotReasoning, d.Delta)
		} else if d.Kind == "text" {
			gotText = append(gotText, d.Delta)
		}
	}
	if strings.Join(gotReasoning, "") != "先思考" || strings.Join(gotText, "") != "你好" {
		t.Fatalf("ephemeral deltas mismatch: reasoning=%v text=%v", gotReasoning, gotText)
	}
	events := eventsForRun(t, svc, testRunID)
	kinds := map[string]int{}
	for _, event := range events {
		kinds[event.Kind]++
	}
	for _, required := range []string{"message_start", "message_end", "context_usage"} {
		if kinds[required] == 0 {
			t.Fatalf("missing checkpoint event %s in %v", required, kinds)
		}
	}
	if kinds["message_delta"] != 0 || kinds["reasoning_delta"] != 0 {
		t.Fatalf("ephemeral deltas must not be persisted to PG: %v", kinds)
	}
	if kinds["unknown_future_event"] != 0 {
		t.Fatal("unknown event must not be persisted as UI event")
	}
	run, found, err := svc.store.GetRun(ctx, testRunID)
	if err != nil || !found {
		t.Fatalf("load run: %v", err)
	}
	state, _ := parseRunState(run.StateJSON)
	if state.FinalText != "你好" || state.SessionRevision != 1 {
		t.Fatalf("state not updated: %+v", state)
	}
	if strings.TrimSpace(state.LastErrorCode) != "" {
		t.Fatalf("unexpected error state: %+v", state)
	}
	session, exists, err := svc.store.LatestPiSessionByRun(ctx, testRunID)
	if err != nil || !exists || !strings.Contains(session.SessionJSONL, `"version":3`) {
		t.Fatalf("pi session snapshot missing: %+v err=%v", session, err)
	}
}

func TestHandleModelResumesActiveTaskAndContinuesProviderItems(t *testing.T) {
	ports, modelStep, _, _, _, _ := newTestPorts()
	modelStep.execute = func(input agentdto.ModelStepInput, onDelta func(kind, delta string)) (agentdto.ModelStepResult, error) {
		if onDelta != nil {
			onDelta("text", "续")
		}
		return agentdto.ModelStepResult{
			Text:          "续",
			ResponseItems: []map[string]any{{"type": "reasoning", "id": "rs-1", "summary": []any{}}},
			ToolCalls:     []agentdto.BridgeToolCall{{ID: "call-1", Name: "get_canvas_summary", Arguments: []byte(`{}`), ThoughtSignature: "sig-1"}},
		}, nil
	}
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	deltaCh, unsubDelta := svc.Broker().SubscribeDelta(testRunID)
	defer unsubDelta()
	resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID,
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"读取画布"}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.ErrorCode != "" || resp.Text != "续" {
		t.Fatalf("direct stream response unexpected: %+v", resp)
	}
	run, _, _ := svc.store.GetRun(ctx, testRunID)
	state, _ := parseRunState(run.StateJSON)
	if state.InFlightStep != 0 {
		t.Fatalf("in-flight state must clear after step success: %+v", state)
	}
	if len(deltaCh) != 1 {
		t.Fatalf("expected 1 ephemeral delta, got %d", len(deltaCh))
	}
	if d := <-deltaCh; d.Kind != "text" || d.Delta != "续" {
		t.Fatalf("direct stream ephemeral delta wrong: %+v", d)
	}
	if persistedDeltas := findEventPayload(t, svc, testRunID, "message_delta"); len(persistedDeltas) != 0 {
		t.Fatalf("ephemeral deltas must not be persisted to PG: %+v", persistedDeltas)
	}
	ends := findEventPayload(t, svc, testRunID, "message_end")
	if len(ends) != 1 || ends[0]["text"] != "续" {
		t.Fatalf("authoritative message_end checkpoint missing: %+v", ends)
	}

	// 下一模型步应恢复上一轮 provider responseItems 与 toolCall thoughtSignature。
	modelStep.execute = func(_ agentdto.ModelStepInput, _ func(kind, delta string)) (agentdto.ModelStepResult, error) {
		return agentdto.ModelStepResult{Text: "完成"}, nil
	}
	_, err = svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID,
		Messages: []json.RawMessage{
			json.RawMessage(`{"role":"user","content":"继续"}`),
			json.RawMessage(`{"role":"assistant","content":[{"type":"text","text":"续"},{"type":"toolCall","id":"call-1","name":"get_canvas_summary","arguments":{}}]}`),
			json.RawMessage(`{"role":"toolResult","toolCallId":"call-1","toolName":"get_canvas_summary","content":"{}"}`),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := modelStep.snapshot()
	if len(calls) != 2 {
		t.Fatalf("expected two model calls, got %d", len(calls))
	}
	var assistant map[string]any
	for _, message := range calls[1].Messages {
		if stringValue(message["role"]) == "assistant" {
			assistant = message
		}
	}
	if assistant == nil {
		t.Fatalf("assistant message missing: %+v", calls[1].Messages)
	}
	items, _ := assistant["responseItems"].([]map[string]any)
	if len(items) != 1 || items[0]["id"] != "rs-1" {
		t.Fatalf("responseItems not restored: %+v", assistant)
	}
	toolCalls, _ := assistant["toolCalls"].([]map[string]any)
	if len(toolCalls) != 1 || toolCalls[0]["thoughtSignature"] != "sig-1" {
		t.Fatalf("thoughtSignature not restored: %+v", assistant)
	}
}

func TestHandleModelStreamsRealDeltasAndRetryDiscardCounts(t *testing.T) {
	ports, modelStep, _, _, _, _ := newTestPorts()
	attempts := 0
	modelStep.execute = func(input agentdto.ModelStepInput, onDelta func(kind, delta string)) (agentdto.ModelStepResult, error) {
		attempts++
		if attempts == 1 {
			onDelta("reasoning", "思考")
			onDelta("text", "失败的一半")
			return agentdto.ModelStepResult{ErrorCode: "step_timeout", Error: "单步模型调用超时", Retryable: true}, nil
		}
		onDelta("text", "完整结果")
		return agentdto.ModelStepResult{Text: "完整结果"}, nil
	}
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	deltaCh, unsubDelta := svc.Broker().SubscribeDelta(testRunID)
	defer unsubDelta()
	resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID,
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"开始"}`)},
	})
	if err != nil || resp.ErrorCode != "" || resp.Text != "完整结果" {
		t.Fatalf("stream retry response wrong: %+v err=%v", resp, err)
	}
	var reasonings, texts []string
	deltaMsgIDs := map[string]bool{}
	for len(deltaCh) > 0 {
		d := <-deltaCh
		deltaMsgIDs[d.MessageID] = true
		if d.Kind == "reasoning" {
			reasonings = append(reasonings, d.Delta)
		} else {
			texts = append(texts, d.Delta)
		}
	}
	if len(reasonings) != 1 || reasonings[0] != "思考" {
		t.Fatalf("reasoning delta missing: %+v", reasonings)
	}
	if len(texts) != 2 || texts[0] != "失败的一半" || texts[1] != "完整结果" {
		t.Fatalf("text deltas wrong: %+v", texts)
	}
	if len(deltaMsgIDs) != 1 || deltaMsgIDs[""] {
		t.Fatalf("retry deltas must share single non-empty messageId: %v", deltaMsgIDs)
	}
	if persistedDeltas := findEventPayload(t, svc, testRunID, "message_delta"); len(persistedDeltas) != 0 {
		t.Fatalf("message_delta must not be persisted to PG: %+v", persistedDeltas)
	}
	if persistedReasonings := findEventPayload(t, svc, testRunID, "reasoning_delta"); len(persistedReasonings) != 0 {
		t.Fatalf("reasoning_delta must not be persisted to PG: %+v", persistedReasonings)
	}
	starts := findEventPayload(t, svc, testRunID, "message_start")
	ends := findEventPayload(t, svc, testRunID, "message_end")
	if len(starts) != 1 || len(ends) != 1 {
		t.Fatalf("expected exactly 1 message_start and 1 message_end, got starts=%d ends=%d", len(starts), len(ends))
	}
	msgID := stringValue(starts[0]["messageId"])
	if msgID == "" || stringValue(ends[0]["messageId"]) != msgID || stringValue(ends[0]["text"]) != "完整结果" {
		t.Fatalf("message_start/message_end checkpoint mismatch: start=%+v end=%+v", starts[0], ends[0])
	}
	retries := findEventPayload(t, svc, testRunID, "model_retry")
	if len(retries) != 1 {
		t.Fatalf("model_retry event missing: %+v", retries)
	}
	if stringValue(retries[0]["messageId"]) != msgID {
		t.Fatalf("model_retry must carry messageId=%q for client buffer reset, got %+v", msgID, retries[0])
	}
	if intValue := int(retries[0]["discardTextRunes"].(float64)); intValue != 5 {
		t.Fatalf("expected discardTextRunes=5, got %v (%+v)", retries[0]["discardTextRunes"], retries[0])
	}
	if intValue := int(retries[0]["discardReasoningRunes"].(float64)); intValue != 2 {
		t.Fatalf("expected discardReasoningRunes=2, got %v (%+v)", retries[0]["discardReasoningRunes"], retries[0])
	}
	// Pi 随后回传对应镜像 message_start / message_end 必须被幂等吸收，不产生第二条 message_end。
	if err := svc.HandleEvent(ctx, testFence(testRunID), agentdto.BridgeEventRequest{
		ProtocolVersion: 1, RunID: testRunID, Event: json.RawMessage(`{"type":"message_start","message":{"role":"assistant"}}`),
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.HandleEvent(ctx, testFence(testRunID), agentdto.BridgeEventRequest{
		ProtocolVersion: 1, RunID: testRunID, Event: json.RawMessage(`{"type":"message_end","message":{"role":"assistant","stopReason":"stop","content":[{"type":"text","text":"完整结果"}]}}`),
	}); err != nil {
		t.Fatal(err)
	}
	if len(findEventPayload(t, svc, testRunID, "message_start")) != 1 || len(findEventPayload(t, svc, testRunID, "message_end")) != 1 {
		t.Fatalf("Pi mirror events must not duplicate message_start/message_end")
	}
}

func TestHandleToolReadCacheAndHideReadTools(t *testing.T) {
	ports, modelStep, _, canvas, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()

	call := func(callID, name, args string) agentdto.BridgeToolResponse {
		t.Helper()
		resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: callID, Name: name, Arguments: json.RawMessage(args),
		})
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	svc.tryStartRunSession(testRunID)
	defer svc.finishRunSession(testRunID)
	first := call("read-1", "get_node", `{"nodeId":"n1"}`)
	if !mustToolDetails(t, first)["ok"].(bool) {
		t.Fatalf("first read failed: %+v", first.Details)
	}
	before := canvas.projectCalls()
	second := call("read-2", "get_node", `{"nodeId":"n1"}`)
	if !mustToolDetails(t, second)["ok"].(bool) {
		t.Fatalf("cached read failed: %+v", second.Details)
	}
	if canvas.projectCalls() != before+1 {
		t.Fatalf("缓存命中仍须核验当前版本和访问权: %d -> %d", before, canvas.projectCalls())
	}
	canvas.mu.Lock()
	canvas.project.Revision++
	testFindNode(canvas.project.Nodes, "n1")["title"] = "跨标签更新"
	canvas.mu.Unlock()
	changed := call("read-new-version", "get_node", `{"nodeId":"n1"}`)
	raw, _ := json.Marshal(changed.Details)
	if !strings.Contains(string(raw), "跨标签更新") {
		t.Fatalf("返回过期节点: %s", raw)
	}
	original := call("read-1", "get_node", `{"nodeId":"n1"}`)
	raw, _ = json.Marshal(original.Details)
	if strings.Contains(string(raw), "跨标签更新") {
		t.Fatal("原调用回执被改写")
	}
	// 累计 6 次只读后，下个模型步隐藏只读工具。
	call("read-3", "get_canvas_summary", `{}`)
	call("read-4", "get_selected_nodes", `{}`)
	call("read-5", "get_upstream_nodes", `{"nodeId":"n1"}`)
	call("read-6", "get_downstream_nodes", `{"nodeId":"n1"}`)
	call("read-7", "get_connected_nodes", `{"nodeId":"n1"}`)
	run, _, _ := svc.store.GetRun(ctx, testRunID)
	state, _ := parseRunState(run.StateJSON)
	if !state.HideReadToolsForNextStep {
		t.Fatalf("read tools should be hidden after 6 reads: %+v", state)
	}

	resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID,
		Tools: []map[string]any{
			{"type": "function", "function": map[string]any{"name": "get_node"}},
			{"type": "function", "function": map[string]any{"name": "create_text_node"}},
		},
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"继续"}`)},
	})
	if err != nil || resp.ErrorCode != "" {
		t.Fatalf("model step after hide failed: %+v err=%v", resp, err)
	}
	calls := modelStep.snapshot()
	if len(calls) != 1 {
		t.Fatalf("expected one model call, got %d", len(calls))
	}
	if len(calls[0].Tools) != 1 || stringValue(calls[0].Tools[0]["function"].(map[string]any)["name"]) != "create_text_node" {
		t.Fatalf("read-only tools should be filtered from next model tools: %+v", calls[0].Tools)
	}
	run, _, _ = svc.store.GetRun(ctx, testRunID)
	state, _ = parseRunState(run.StateJSON)
	if state.HideReadToolsForNextStep {
		t.Fatal("hide flag should be consumed after next model step")
	}
}
