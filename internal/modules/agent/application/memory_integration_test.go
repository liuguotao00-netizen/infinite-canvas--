package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentservice "mfncanvas/internal/modules/agent/service"
)

func insertRunContextForTest(t *testing.T, svc *Service, userID, projectID, prompt, runID, mode string) *agentmodel.AgentRunContext {
	t.Helper()
	ctx := context.Background()
	if mode == "" {
		mode = agentdto.AgentMemoryModeAuto
	}
	profileView, err := svc.AgentProfile(ctx, userID, projectID)
	if err != nil {
		t.Fatal(err)
	}
	profileLayers := make([]agentservice.ProfileLayerContent, 0, len(profileView.Layers))
	for _, layer := range profileView.Layers {
		if strings.TrimSpace(layer.Content) == "" {
			continue
		}
		profileLayers = append(profileLayers, agentservice.ProfileLayerContent{
			Scope: layer.Scope, CanvasID: layer.CanvasID, Content: layer.Content, Revision: layer.Revision, Hash: layer.Hash,
		})
	}
	runCtx := &agentmodel.AgentRunContext{RunID: runID, MemoryMode: mode, ProfileJSON: agentservice.BuildProfileSnapshotText(profileLayers), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if mode != agentdto.AgentMemoryModeOff {
		data, err := svc.memory.BuildRunContext(ctx, userID, projectID, prompt, runID)
		if err != nil {
			t.Fatal(err)
		}
		runCtx.MemoryMode = data.MemoryMode
		runCtx.MemoryJSON = data.MemoryJSON
		runCtx.WorkRecallJSON = data.WorkRecallJSON
		runCtx.ProfileJSON = data.ProfileJSON
	}
	if err := svc.store.CreateRunContext(ctx, runCtx); err != nil {
		t.Fatal(err)
	}
	return runCtx
}

func memoryToolNamesFromOpenAI(t *testing.T, tools []map[string]any) []string {
	t.Helper()
	names := make([]string, 0, len(tools))
	for _, item := range tools {
		if fn, ok := item["function"].(map[string]any); ok {
			if name, _ := fn["name"].(string); name != "" {
				names = append(names, name)
			}
		}
	}
	return names
}

func TestCreateRunFreezesMemoryAndProfileContext(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	if _, err := svc.SaveMemoryDocument(ctx, "u1", 1, []agentdto.MemoryEntryInput{{Section: "user", Text: "用户喜欢冷色调电影感"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateAgentProfile(ctx, "u1", agentdto.AgentProfileUpdateRequest{Scope: "user", Content: "回答先给结论", ExpectedRevision: 0}); err != nil {
		t.Fatal(err)
	}
	resp, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ConversationID: "c1", ProjectID: "p1", Prompt: "请记住我的偏好", IdempotencyKey: "idem-memory-run",
		ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	runCtx, found, err := svc.store.GetRunContext(ctx, resp.Run.ID)
	if err != nil || !found || runCtx == nil {
		t.Fatalf("run context missing: %+v %v", runCtx, err)
	}
	if runCtx.MemoryMode != "auto" || !strings.Contains(runCtx.MemoryJSON, "用户喜欢冷色调电影感") || !strings.Contains(runCtx.MemoryJSON, "nudge") || !strings.Contains(runCtx.ProfileJSON, "回答先给结论") {
		t.Fatalf("frozen context wrong: %+v", runCtx)
	}
	run, runFound, err := svc.store.GetRun(ctx, resp.Run.ID)
	if err != nil || !runFound || run == nil {
		t.Fatalf("run not found: %v", err)
	}
	state, _ := parseRunState(run.StateJSON)
	if state.MemoryMode != "auto" {
		t.Fatalf("run state memory mode wrong: %+v", state)
	}
}

func TestHandleModelInjectsFrozenContextMessagesOncePerStep(t *testing.T) {
	ports, modelStep, _, _, _, _ := newTestPorts()
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		return agentdto.ModelStepResult{Text: "好的", TaskID: "task-1"}, nil
	}
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	if _, err := svc.SaveMemoryDocument(ctx, "u1", 1, []agentdto.MemoryEntryInput{{Section: "user", Text: "用户喜欢冷色调电影感"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateAgentProfile(ctx, "u1", agentdto.AgentProfileUpdateRequest{Scope: "user", Content: "回答先给结论", ExpectedRevision: 0}); err != nil {
		t.Fatal(err)
	}
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		state, _ := parseRunState(run.StateJSON)
		state.MemoryMode = agentdto.AgentMemoryModeAuto
		run.StateJSON = encodeRunState(state)
	})
	insertRunContextForTest(t, svc, "u1", "p1", "请记住我的偏好", testRunID, agentdto.AgentMemoryModeAuto)
	req := agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID,
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"你好"}`)},
	}
	for step := 0; step < 2; step++ {
		if resp, err := svc.HandleModel(ctx, testFence(testRunID), req); err != nil || resp.ErrorCode != "" {
			t.Fatalf("step %d failed: %+v err=%v", step, resp, err)
		}
	}
	calls := modelStep.snapshot()
	if len(calls) != 2 {
		t.Fatalf("expected 2 model steps, got %d", len(calls))
	}
	for _, call := range calls {
		if len(call.Messages) != 3 {
			t.Fatalf("expected profile+memory+user (3 messages), got %d: %+v", len(call.Messages), call.Messages)
		}
		if !strings.HasPrefix(stringValue(call.Messages[0]["content"]), agentservice.ProfileContextHeader) ||
			!strings.HasPrefix(stringValue(call.Messages[1]["content"]), agentservice.MemoryContextHeader) ||
			call.Messages[2]["content"] != "你好" {
			t.Fatalf("context injection order wrong: %+v", call.Messages)
		}
	}
	// 注入仅存在于模型请求，不写回 Pi session 目录。
	if _, err := json.Marshal(req.Messages); err != nil {
		t.Fatal(err)
	}
}

func TestHandleModelOffMemoryHidesMemoryToolsAndKeepsProfile(t *testing.T) {
	ports, modelStep, _, _, _, _ := newTestPorts()
	var upstreamTools []string
	var messages []map[string]any
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		upstreamTools = memoryToolNamesFromOpenAI(t, input.Tools)
		messages = input.Messages
		return agentdto.ModelStepResult{Text: "ok", TaskID: "task-1"}, nil
	}
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	if _, err := svc.SaveMemoryDocument(ctx, "u1", 1, []agentdto.MemoryEntryInput{{Section: "user", Text: "关闭时不应出现"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateAgentProfile(ctx, "u1", agentdto.AgentProfileUpdateRequest{Scope: "user", Content: "偏好仍注入", ExpectedRevision: 0}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateMemorySettings(ctx, "u1", "off"); err != nil {
		t.Fatal(err)
	}
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		state, _ := parseRunState(run.StateJSON)
		state.MemoryMode = agentdto.AgentMemoryModeOff
		run.StateJSON = encodeRunState(state)
	})
	insertRunContextForTest(t, svc, "u1", "p1", "你好", testRunID, agentdto.AgentMemoryModeOff)
	req := agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID,
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"你好"}`)},
		Tools: []map[string]any{
			{"type": "function", "function": map[string]any{"name": "memory_update"}},
			{"type": "function", "function": map[string]any{"name": "memory_search"}},
			{"type": "function", "function": map[string]any{"name": "get_node"}},
		},
	}
	if resp, err := svc.HandleModel(ctx, testFence(testRunID), req); err != nil || resp.ErrorCode != "" {
		t.Fatalf("off model step failed: %+v %v", resp, err)
	}
	for _, name := range upstreamTools {
		if name == "memory_update" || name == "memory_search" {
			t.Fatalf("memory tools must be hidden when off: %v", upstreamTools)
		}
	}
	if len(upstreamTools) == 0 || strings.Contains(strings.Join(upstreamTools, ","), "get_node") == false {
		t.Fatalf("get_node should remain exposed: %v", upstreamTools)
	}
	joined := ""
	for _, message := range messages {
		joined += stringValue(message["content"]) + "\n"
	}
	if strings.Contains(joined, agentservice.MemoryContextHeader) || strings.Contains(joined, "关闭时不应出现") || !strings.Contains(joined, agentservice.ProfileContextHeader) || !strings.Contains(joined, "偏好仍注入") {
		t.Fatalf("off injection wrong: %s", joined)
	}
	// 直接调用 memory_update 也必须被条件门控拒绝。
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "c-off-memory", Name: "memory_update",
		Arguments: json.RawMessage(`{"operations":[{"action":"add","section":"user","text":"关闭时不应写入"}]}`),
	})
	if err != nil || resp.Details["code"] != "tool_unavailable" {
		t.Fatalf("memory_update should be unavailable when off: %+v err=%v", resp, err)
	}
}

func TestHandleToolMemoryUpdateEventReplayAndSnapshotFreeze(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	if _, err := svc.SaveMemoryDocument(ctx, "u1", 1, []agentdto.MemoryEntryInput{{Section: "user", Text: "用户喜欢冷色调电影感"}}); err != nil {
		t.Fatal(err)
	}
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		state, _ := parseRunState(run.StateJSON)
		state.MemoryMode = agentdto.AgentMemoryModeAuto
		run.StateJSON = encodeRunState(state)
	})
	insertRunContextForTest(t, svc, "u1", "p1", "你好", testRunID, agentdto.AgentMemoryModeAuto)
	updateReq := agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "c-memory-update", Name: "memory_update",
		Arguments: json.RawMessage(`{"operations":[{"action":"add","section":"notes","text":"生成旁白时使用沉稳男声"}],"reason":"用户提出偏好"}`),
	}
	resp, err := svc.HandleTool(ctx, testFence(testRunID), updateReq)
	if err != nil || resp.IsError || resp.Details["status"] != "applied" {
		t.Fatalf("memory_update failed: %+v err=%v", resp, err)
	}
	events := eventsForRun(t, svc, testRunID)
	foundMemoryEvent := false
	for _, event := range events {
		if event.Kind != agentdto.EventMemoryUpdated {
			continue
		}
		var payload map[string]any
		_ = json.Unmarshal([]byte(event.PayloadJSON), &payload)
		if payload["status"] == "applied" && payload["revisionId"] != "" {
			foundMemoryEvent = true
		}
	}
	if !foundMemoryEvent {
		t.Fatalf("memory_updated event missing: %+v", events)
	}
	doc, _ := svc.MemoryDocument(ctx, "u1")
	if len(doc.Entries) != 2 {
		t.Fatalf("memory should update document: %+v", doc)
	}
	// 注入快照保持冻结，不因本轮记忆更新改变。
	runCtx, _, _ := svc.store.GetRunContext(ctx, testRunID)
	if strings.Contains(runCtx.MemoryJSON, "沉稳男声") {
		t.Fatalf("frozen run context must not refresh mid-run: %s", runCtx.MemoryJSON)
	}
	// 同一 callId 重放不重复写。
	replay, err := svc.HandleTool(ctx, testFence(testRunID), updateReq)
	if err != nil || replay.IsError || replay.Details["status"] != "applied" {
		t.Fatalf("memory_update replay failed: %+v err=%v", replay, err)
	}
	doc2, _ := svc.MemoryDocument(ctx, "u1")
	if len(doc2.Entries) != 2 || doc2.Revision != doc.Revision {
		t.Fatalf("replay must not duplicate memory: before=%+v after=%+v", doc, doc2)
	}
}

func TestHandleToolMemoryUpdateRunLimitReturnsStructuredError(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		state, _ := parseRunState(run.StateJSON)
		state.MemoryMode = agentdto.AgentMemoryModeAuto
		run.StateJSON = encodeRunState(state)
	})
	insertRunContextForTest(t, svc, "u1", "p1", "记住这些", testRunID, agentdto.AgentMemoryModeAuto)
	for i := 0; i < agentservice.MemoryCallsPerRun; i++ {
		req := agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: fmt.Sprintf("c-limit-%d", i), Name: "memory_update",
			Arguments: json.RawMessage(fmt.Sprintf(`{"operations":[{"action":"add","section":"notes","text":"上限测试记忆 %d"}]}`, i)),
		}
		resp, err := svc.HandleTool(ctx, testFence(testRunID), req)
		if err != nil || resp.IsError || resp.Details["status"] != "applied" {
			t.Fatalf("memory_update %d failed: %+v err=%v", i, resp, err)
		}
	}
	before, err := svc.MemoryDocument(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "c-limit-over", Name: "memory_update",
		Arguments: json.RawMessage(`{"operations":[{"action":"add","section":"notes","text":"超过上限"}]}`),
	})
	if err != nil || !resp.IsError || resp.Details["code"] != "tool_error" {
		t.Fatalf("over-limit call should return structured error: %+v err=%v", resp, err)
	}
	after, err := svc.MemoryDocument(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != before.Revision || len(after.Entries) != len(before.Entries) {
		t.Fatalf("over-limit call must not mutate memory: before=%+v after=%+v", before, after)
	}
	// 失败结果也要可重放，避免 Bridge 重试时重复执行。
	replay, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "c-limit-over", Name: "memory_update",
		Arguments: json.RawMessage(`{"operations":[{"action":"add","section":"notes","text":"超过上限"}]}`),
	})
	if err != nil || !replay.IsError || replay.Details["code"] != "tool_error" {
		t.Fatalf("failed call replay mismatch: %+v err=%v", replay, err)
	}
}

func TestAdminMemoryDocumentsRequiresAdminRole(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	if _, err := svc.AdminMemoryDocuments(ctx, "user", "u1", 1, 20); err == nil {
		t.Fatal("non-admin role should be forbidden at application layer")
	} else if !strings.Contains(err.Error(), "权限不足") {
		t.Fatalf("unexpected non-admin error: %v", err)
	}
	res, err := svc.AdminMemoryDocuments(ctx, "admin", "u1", 1, 20)
	if err != nil {
		t.Fatalf("admin role should access documents: %v", err)
	}
	if res.Page != 1 || res.PageSize != 20 || res.Total != 0 {
		t.Fatalf("unexpected pagination meta: %+v", res)
	}
}

func TestProfileReadToolReturnsFrozenProfile(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	if _, err := svc.UpdateAgentProfile(ctx, "u1", agentdto.AgentProfileUpdateRequest{Scope: "user", Content: "回答先给结论", ExpectedRevision: 0}); err != nil {
		t.Fatal(err)
	}
	insertActiveRun(t, svc, nil)
	insertRunContextForTest(t, svc, "u1", "p1", "你好", testRunID, agentdto.AgentMemoryModeAuto)
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "c-profile-read", Name: "agent_profile_read", Arguments: json.RawMessage(`{}`),
	})
	if err != nil || resp.IsError || resp.Details["ok"] != true {
		t.Fatalf("agent_profile_read failed: %+v err=%v", resp, err)
	}
	if !strings.Contains(stringValue(resp.Details["text"]), "回答先给结论") {
		t.Fatalf("profile read content wrong: %+v", resp.Details)
	}
}
