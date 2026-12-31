package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	prommodel "github.com/prometheus/client_model/go"
	"gorm.io/gorm"

	"mfncanvas/internal/modules/agent/application/toolgate"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/modules/agent/toolcatalog"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
)

type fakeToolPolicyPort struct {
	mu       sync.Mutex
	policy   agentdto.ToolPolicy
	readErr  error
	saveErr  error
	saves    []agentdto.ToolPolicy
	saveHook func(actorID string, expectedRevision int64, disabled []string) (agentdto.ToolPolicy, error)
}

func (f *fakeToolPolicyPort) ReadToolPolicy(context.Context) (agentdto.ToolPolicy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readErr != nil {
		return agentdto.ToolPolicy{}, f.readErr
	}
	return agentdto.ToolPolicy{Revision: f.policy.Revision, DisabledTools: append([]string(nil), f.policy.DisabledTools...)}, nil
}

func (f *fakeToolPolicyPort) SaveToolPolicy(_ context.Context, actorID string, expectedRevision int64, disabled []string) (agentdto.ToolPolicy, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveHook != nil {
		return f.saveHook(actorID, expectedRevision, disabled)
	}
	if f.saveErr != nil {
		return agentdto.ToolPolicy{}, f.saveErr
	}
	if f.policy.Revision == 1 && expectedRevision == 0 {
		// 允许测试显式初始化。
	}
	if f.policy.Revision == 0 {
		f.policy.Revision = 1
	}
	if f.policy.Revision != expectedRevision {
		return agentdto.ToolPolicy{}, kernel.Conflict("Agent 工具配置已被其他管理员修改，请刷新后重新确认")
	}
	f.policy = agentdto.ToolPolicy{Revision: f.policy.Revision + 1, DisabledTools: append([]string(nil), disabled...)}
	f.saves = append(f.saves, f.policy)
	return f.policy, nil
}

func (f *fakeToolPolicyPort) set(disabled ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.policy.Revision == 0 {
		f.policy.Revision = 1
	}
	f.policy.DisabledTools = append([]string(nil), disabled...)
	f.policy.Revision++
}

func (f *fakeToolPolicyPort) setPolicyTagged(revision int64, disabled ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.policy = agentdto.ToolPolicy{Revision: revision, DisabledTools: append([]string(nil), disabled...)}
}

func newPolicyTestService(t *testing.T, ports Ports, metrics *observability.Metrics, logger *slog.Logger) (*gorm.DB, *Service) {
	t.Helper()
	db := testdb.OpenTestDB(t)
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	metricsValue := metrics
	if metricsValue == nil {
		metricsValue = observability.NewMetrics()
	}
	svc := NewService(db, ports, Config{
		InstanceID: "test-instance", LeaseTTL: 5 * time.Second, LeaseHeartbeat: time.Second,
		RecoveryInterval: time.Second, CleanupInterval: time.Second, RunRetention: 24 * time.Hour, RunTimeout: 30 * time.Second,
	}, logger, metricsValue)
	t.Cleanup(func() { svc.Close(time.Second) })
	return db, svc
}

func toolNamesFromOpenAI(items []map[string]any) []string {
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, toolgate.ToolNameFromOpenAIItem(item))
	}
	return names
}

func containsName(names []string, target string) bool {
	for _, name := range names {
		if name == target {
			return true
		}
	}
	return false
}

func metricCounterValue(t *testing.T, collector prometheus.Collector) float64 {
	t.Helper()
	ch := make(chan prometheus.Metric, 8)
	collector.Collect(ch)
	close(ch)
	for metric := range ch {
		var payload prommodel.Metric
		if err := metric.Write(&payload); err != nil {
			t.Fatal(err)
		}
		if payload.Counter != nil {
			return payload.GetCounter().GetValue()
		}
	}
	return 0
}

func TestEvaluateToolsAdminDisabledWinsOverConditions(t *testing.T) {
	allowed, decisions := toolgate.Evaluate(toolcatalog.RuntimeContext{}, agentdto.ToolPolicy{
		Revision: 2, DisabledTools: []string{"analyze_video", "get_node"},
	})
	allowedNames := map[string]bool{}
	for _, definition := range allowed {
		allowedNames[definition.Name] = true
	}
	if allowedNames["get_node"] || allowedNames["analyze_video"] || allowedNames["read_skill_file"] {
		t.Fatalf("unexpected allowed tools: %v", allowedNames)
	}
	if !allowedNames["generate_image"] {
		t.Fatal("unrelated tool should remain allowed")
	}
	if decisions["analyze_video"].Reason != toolRejectReasonDisabled {
		t.Fatalf("admin disable must win over condition: %+v", decisions["analyze_video"])
	}
	if decisions["get_node"].Reason != toolRejectReasonDisabled {
		t.Fatalf("get_node should be disabled: %+v", decisions["get_node"])
	}
	if decisions["read_skill_file"].Reason != toolRejectReasonConditionUnmet || len(decisions["read_skill_file"].Conditions) != 1 || decisions["read_skill_file"].Conditions[0].Label == "" {
		t.Fatalf("read_skill_file condition unmet details wrong: %+v", decisions["read_skill_file"])
	}
}

func TestHandleModelFiltersToolsAndDisabledToolCallsStayPaired(t *testing.T) {
	ports, modelStep, _, canvas, _, _ := newTestPorts()
	policy := &fakeToolPolicyPort{}
	policy.setPolicyTagged(3, "get_node")
	ports.Governance.ToolPolicy = policy
	ctx := context.Background()

	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		upstreamNames := toolNamesFromOpenAI(input.Tools)
		if containsName(upstreamNames, "get_node") || containsName(upstreamNames, "analyze_video") || !containsName(upstreamNames, "get_canvas_summary") {
			t.Fatalf("upstream tools must follow policy and conditions: %v", upstreamNames)
		}
		return agentdto.ModelStepResult{
			Text: "继续", TaskID: "task-1",
			ToolCalls: []agentdto.BridgeToolCall{
				{ID: "c-disabled", Name: "get_node", Arguments: json.RawMessage(`{"nodeId":"n1"}`)},
				{ID: "c-condition", Name: "analyze_video", Arguments: json.RawMessage(`{"nodeId":"v1","question":"画面"}`)},
				{ID: "c-ok", Name: "get_canvas_summary", Arguments: json.RawMessage(`{}`)},
			},
		}, nil
	}
	_, svc := newPolicyTestService(t, ports, nil, nil)
	insertActiveRun(t, svc, nil)

	resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID,
		Tools: []map[string]any{
			{"type": "function", "function": map[string]any{"name": "get_node", "parameters": map[string]any{}}},
			{"type": "function", "function": map[string]any{"name": "analyze_video", "parameters": map[string]any{}}},
			{"type": "function", "function": map[string]any{"name": "get_canvas_summary", "parameters": map[string]any{}}},
		},
	})
	if err != nil || resp.ErrorCode != "" {
		t.Fatalf("HandleModel failed: %+v err=%v", resp, err)
	}
	if len(resp.ToolCalls) != 3 {
		t.Fatalf("disabled/condition tool calls must not be silently dropped in model response: %+v", resp.ToolCalls)
	}
	modelCallsBeforeTools := len(modelStep.snapshot())
	byID := map[string]agentdto.BridgeToolCall{}
	for _, call := range resp.ToolCalls {
		byID[call.ID] = call
	}
	if byID["c-disabled"].Name != "get_node" || byID["c-condition"].Name != "analyze_video" || byID["c-ok"].Name != "get_canvas_summary" {
		t.Fatalf("tool call identity mismatch: %+v", byID)
	}

	// 同一批调用：禁用/条件不满足分别返回结构化结果，正常调用继续执行。
	disabledResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "c-disabled", Name: "get_node", Arguments: json.RawMessage(`{"nodeId":"n1"}`),
	})
	if err != nil || disabledResp.Details["code"] != "tool_disabled" || !disabledResp.IsError {
		t.Fatalf("disabled tool should return structured tool_disabled: %+v err=%v", disabledResp, err)
	}
	conditionResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "c-condition", Name: "analyze_video", Arguments: json.RawMessage(`{"nodeId":"v1","question":"画面"}`),
	})
	if err != nil || conditionResp.Details["code"] != "tool_unavailable" || !conditionResp.IsError || !strings.Contains(stringValue(conditionResp.Details["message"]), "视频分析") {
		t.Fatalf("condition-unmet tool should return tool_unavailable with reason: %+v err=%v", conditionResp, err)
	}
	okResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "c-ok", Name: "get_canvas_summary", Arguments: json.RawMessage(`{}`),
	})
	if err != nil || okResp.IsError || okResp.Details["ok"] != true {
		t.Fatalf("allowed tool in same batch should execute: %+v err=%v", okResp, err)
	}
	if canvas.applyCount() != 0 {
		t.Fatalf("rejected tools must not mutate canvas, apply=%d", canvas.applyCount())
	}
	if len(ports.Workspace.Video.(*fakeVideoAnalysis).starts) != 0 || len(modelStep.snapshot()) != modelCallsBeforeTools {
		t.Fatalf("condition-unmet analyze_video must not execute: starts=%v modelCalls=%d", ports.Workspace.Video.(*fakeVideoAnalysis).starts, len(modelStep.snapshot())-modelCallsBeforeTools)
	}
}

func TestDynamicPolicyChangesAcrossBoundariesAndReenable(t *testing.T) {
	ports, modelStep, _, _, _, _ := newTestPorts()
	policy := &fakeToolPolicyPort{policy: agentdto.ToolPolicy{Revision: 1, DisabledTools: []string{}}}
	ports.Governance.ToolPolicy = policy
	ctx := context.Background()
	var upstreamTools []string
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		upstreamTools = toolNamesFromOpenAI(input.Tools)
		return agentdto.ModelStepResult{Text: "ok", TaskID: "task-1"}, nil
	}
	_, svc := newPolicyTestService(t, ports, nil, nil)
	insertActiveRun(t, svc, nil)
	req := agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID,
		Tools: []map[string]any{
			{"type": "function", "function": map[string]any{"name": "get_node"}},
			{"type": "function", "function": map[string]any{"name": "generate_image"}},
		},
	}
	if resp, err := svc.HandleModel(ctx, testFence(testRunID), req); err != nil || resp.ErrorCode != "" {
		t.Fatalf("step 1 failed: %+v %v", resp, err)
	}
	if !containsName(upstreamTools, "get_node") || !containsName(upstreamTools, "generate_image") {
		t.Fatalf("step 1 should expose both tools: %v", upstreamTools)
	}

	// 模型步骤之间禁用 get_node，下一步不再下发。
	policy.set("get_node")
	if resp, err := svc.HandleModel(ctx, testFence(testRunID), req); err != nil || resp.ErrorCode != "" {
		t.Fatalf("step 2 failed: %+v %v", resp, err)
	}
	if containsName(upstreamTools, "get_node") || !containsName(upstreamTools, "generate_image") {
		t.Fatalf("step 2 should filter disabled tool: %v", upstreamTools)
	}

	// 模型已经看到工具后、执行前再禁用，Bridge 仍必须拒绝。
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		return agentdto.ModelStepResult{Text: "", TaskID: "task-1", ToolCalls: []agentdto.BridgeToolCall{
			{ID: "c-race", Name: "get_node", Arguments: json.RawMessage(`{"nodeId":"n1"}`)},
		}}, nil
	}
	if resp, err := svc.HandleModel(ctx, testFence(testRunID), req); err != nil || resp.ErrorCode != "" || len(resp.ToolCalls) != 1 {
		t.Fatalf("step 3 failed: %+v %v", resp, err)
	}
	rejected, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "c-race", Name: "get_node", Arguments: json.RawMessage(`{"nodeId":"n1"}`),
	})
	if err != nil || rejected.Details["code"] != "tool_disabled" || !rejected.IsError {
		t.Fatalf("execution-time policy disable must reject tool: %+v err=%v", rejected, err)
	}

	// 重新启用后，下一次模型步骤和调用恢复。
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		upstreamTools = toolNamesFromOpenAI(input.Tools)
		return agentdto.ModelStepResult{Text: "恢复", TaskID: "task-1"}, nil
	}
	policy.setPolicyTagged(5)
	if resp, err := svc.HandleModel(ctx, testFence(testRunID), req); err != nil || resp.ErrorCode != "" {
		t.Fatalf("step 4 failed: %+v %v", resp, err)
	}
	if !containsName(upstreamTools, "get_node") {
		t.Fatalf("re-enabled tool should be exposed next step: %v", upstreamTools)
	}
	allowed, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "c-reenabled", Name: "get_node", Arguments: json.RawMessage(`{"nodeId":"n1"}`),
	})
	if err != nil || allowed.IsError || allowed.Details["ok"] != true {
		t.Fatalf("re-enabled tool call should execute: %+v err=%v", allowed, err)
	}
}

func TestPolicyReadFailureFailsClosedAndRecordsObservability(t *testing.T) {
	ports, modelStep, _, canvas, _, _ := newTestPorts()
	policy := &fakeToolPolicyPort{readErr: errors.New("settings db down")}
	ports.Governance.ToolPolicy = policy
	metrics := observability.NewMetrics()
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	_, svc := newPolicyTestService(t, ports, metrics, logger)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()

	modelResp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID, Tools: []map[string]any{{"type": "function", "function": map[string]any{"name": "get_node"}}}})
	if err != nil || modelResp.ErrorCode != "policy_unavailable" {
		t.Fatalf("model step should fail closed with policy_unavailable: %+v err=%v", modelResp, err)
	}
	if len(modelStep.snapshot()) != 0 {
		t.Fatal("model step must not be called with stale tools when policy read fails")
	}

	toolResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "c-policy-fail", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"x","content":"secret-argument-value","sourceNodeIds":["n1"]}`),
	})
	if err != nil || toolResp.Details["code"] != "tool_policy_unavailable" || !toolResp.IsError || toolResp.Details["ok"] != false {
		t.Fatalf("tool call should fail closed structurally: %+v err=%v", toolResp, err)
	}
	if canvas.applyCount() != 0 {
		t.Fatal("tool policy failure must not execute side effects")
	}
	if got := metricCounterValue(t, metrics.AgentToolPolicyReadFailures.WithLabelValues("model")); got != 1 {
		t.Fatalf("model policy read failure metric = %v", got)
	}
	if got := metricCounterValue(t, metrics.AgentToolPolicyReadFailures.WithLabelValues("tool")); got != 1 {
		t.Fatalf("tool policy read failure metric = %v", got)
	}
	if got := metricCounterValue(t, metrics.AgentToolPolicyRejections.WithLabelValues("create_text_node", "policy_unavailable")); got != 1 {
		t.Fatalf("policy unavailable rejection metric = %v", got)
	}
	logText := logs.String()
	if !strings.Contains(logText, `"msg":"agent tool policy read failed"`) || !strings.Contains(logText, `"boundary":"tool"`) {
		t.Fatalf("expected structured policy read failure log: %s", logText)
	}
	if strings.Contains(logText, "secret-argument-value") {
		t.Fatalf("structured log must not contain tool arguments: %s", logText)
	}
}

func TestAllToolsDisabledStillAllowsTextOnlyResponse(t *testing.T) {
	ports, modelStep, _, _, _, _ := newTestPorts()
	disabled := toolcatalog.Names()
	ports.Governance.ToolPolicy = &fakeToolPolicyPort{policy: agentdto.ToolPolicy{Revision: 2, DisabledTools: disabled}}
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		if len(input.Tools) != 0 {
			t.Fatalf("all tools disabled must send no tools, got %v", toolNamesFromOpenAI(input.Tools))
		}
		return agentdto.ModelStepResult{Text: "只能文本回复", TaskID: "task-1"}, nil
	}
	_, svc := newPolicyTestService(t, ports, nil, nil)
	insertActiveRun(t, svc, nil)
	resp, err := svc.HandleModel(context.Background(), testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID,
		Tools: []map[string]any{{"type": "function", "function": map[string]any{"name": "get_node"}}},
	})
	if err != nil || resp.ErrorCode != "" || resp.Text != "只能文本回复" {
		t.Fatalf("text-only response failed when all tools disabled: %+v err=%v", resp, err)
	}
}

func TestToolRuntimeContextReflectsSkillPoolAvailability(t *testing.T) {
	ctx := toolRuntimeContext(&runState{
		EnableVideoAnalysis: false,
		SkillPool:           []agentdto.SkillCatalogEntry{{ID: "s1", Source: "user", Name: "个人技能"}},
	})
	if !ctx.HasAvailableSkills || ctx.EnableVideoAnalysis {
		t.Fatalf("runtime context wrong: %+v", ctx)
	}
	_, decisions := toolgate.Evaluate(ctx, agentdto.ToolPolicy{Revision: 1, DisabledTools: []string{}})
	if !decisions["read_skill_file"].Allowed || !decisions["skill_search"].Allowed || decisions["analyze_video"].Allowed {
		t.Fatalf("conditional decisions wrong: read_skill_file=%+v skill_search=%+v analyze_video=%+v", decisions["read_skill_file"], decisions["skill_search"], decisions["analyze_video"])
	}
}

func TestCompletedToolReplaySurvivesLaterDisable(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	policy := &fakeToolPolicyPort{policy: agentdto.ToolPolicy{Revision: 1, DisabledTools: []string{}}}
	ports.Governance.ToolPolicy = policy
	_, svc := newPolicyTestService(t, ports, nil, nil)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	request := agentdto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: "c-replay", Name: "get_node", Arguments: json.RawMessage(`{"nodeId":"n1"}`)}
	first, err := svc.HandleTool(ctx, testFence(testRunID), request)
	if err != nil || first.IsError || first.Details["ok"] != true {
		t.Fatalf("first call should succeed: %+v err=%v", first, err)
	}
	policy.set("get_node")
	replay, err := svc.HandleTool(ctx, testFence(testRunID), request)
	if err != nil || replay.IsError || replay.Details["ok"] != true {
		t.Fatalf("completed call replay must return stored result after disable: %+v err=%v", replay, err)
	}
	fresh, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "c-fresh", Name: "get_node", Arguments: json.RawMessage(`{"nodeId":"n1"}`),
	})
	if err != nil || fresh.Details["code"] != "tool_disabled" {
		t.Fatalf("new call after disable should be rejected: %+v err=%v", fresh, err)
	}
}

func TestAdminToolPolicyViewUpdateValidationAndConflictMetrics(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	policy := &fakeToolPolicyPort{policy: agentdto.ToolPolicy{Revision: 2, DisabledTools: []string{"get_node"}}}
	ports.Governance.ToolPolicy = policy
	metrics := observability.NewMetrics()
	_, svc := newPolicyTestService(t, ports, metrics, nil)
	ctx := context.Background()

	view, err := svc.AdminToolPolicy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if view.Revision != 2 || len(view.Tools) != toolcatalog.ExpectedToolCount || len(view.DisabledTools) != 1 || view.DisabledTools[0] != "get_node" {
		t.Fatalf("unexpected admin view: %+v", view)
	}
	byName := map[string]agentdto.AdminToolItem{}
	for _, item := range view.Tools {
		byName[item.Name] = item
	}
	if byName["get_node"].Enabled || !byName["generate_image"].Enabled {
		t.Fatalf("enabled flags wrong: get_node=%+v generate_image=%+v", byName["get_node"], byName["generate_image"])
	}
	if len(byName["analyze_video"].Conditions) != 1 || byName["analyze_video"].Conditions[0].Key != string(toolcatalog.ConditionVideoAnalysis) {
		t.Fatalf("analyze_video condition missing: %+v", byName["analyze_video"].Conditions)
	}
	if len(byName["read_skill_file"].Conditions) != 1 || byName["read_skill_file"].Conditions[0].Key != string(toolcatalog.ConditionSkillPoolAvailable) {
		t.Fatalf("read_skill_file condition missing: %+v", byName["read_skill_file"].Conditions)
	}
	if len(byName["skill_search"].Conditions) != 1 || byName["skill_search"].Conditions[0].Key != string(toolcatalog.ConditionSkillPoolAvailable) {
		t.Fatalf("skill_search condition missing: %+v", byName["skill_search"].Conditions)
	}

	if _, err := svc.UpdateAdminToolPolicy(ctx, "admin-1", 2, []string{"unknown_tool"}); err == nil {
		t.Fatal("unknown tool must be rejected")
	}
	saved, err := svc.UpdateAdminToolPolicy(ctx, "admin-1", 2, []string{" generate_image ", "get_node", "generate_image"})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Revision != 3 || len(saved.DisabledTools) != 2 || saved.DisabledTools[0] != "generate_image" || saved.DisabledTools[1] != "get_node" {
		t.Fatalf("saved policy wrong: %+v", saved)
	}

	_, err = svc.UpdateAdminToolPolicy(ctx, "admin-2", 2, []string{"get_node"})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 409 {
		t.Fatalf("expected conflict error, got %v", err)
	}
	if got := metricCounterValue(t, metrics.AgentToolPolicyConflicts); got != 1 {
		t.Fatalf("conflict metric = %v", got)
	}
	// 已完成的工具调用 replay 不受后来禁用影响，仍返回历史结果。
	if !agentservice.IsAllowedTool("get_node") {
		t.Fatal("catalog whitelist should still include get_node")
	}
}

func TestToolPolicyRejectionMetricsNormalizesUnknownLabels(t *testing.T) {
	metrics := observability.NewMetrics()
	svc := &Service{metrics: metrics}

	svc.metricsIncToolPolicyRejection("non_existent_hallucinated_tool_12345", "arbitrary_unbounded_reason")
	svc.metricsIncToolPolicyRejection("get_node", toolRejectReasonDisabled)

	if got := metrics.SampleValue("agent_tool_policy_rejections_total", map[string]string{
		"tool": "unknown", "reason": "other",
	}); got != 1 {
		t.Fatalf("normalized unknown/other metric = %v, want 1", got)
	}
	if got := metrics.SampleValue("agent_tool_policy_rejections_total", map[string]string{
		"tool": "non_existent_hallucinated_tool_12345", "reason": "arbitrary_unbounded_reason",
	}); got != 0 {
		t.Fatalf("unbounded tool/reason label must not be emitted, got %v", got)
	}
	if got := metrics.SampleValue("agent_tool_policy_rejections_total", map[string]string{
		"tool": "get_node", "reason": toolRejectReasonDisabled,
	}); got != 1 {
		t.Fatalf("known tool/reason metric = %v, want 1", got)
	}
}
