package application

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

func modelToolRequest(calls []agentdto.BridgeToolCall) *fakeModelStep {
	return &fakeModelStep{execute: func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		return agentdto.ModelStepResult{Text: "", TaskID: "task-model", ToolCalls: calls}, nil
	}}
}

func TestHandleModelStructuralToolBatchRejectsWholeStepWithoutSideEffects(t *testing.T) {
	tooMany := make([]agentdto.BridgeToolCall, 0, 33)
	for i := 0; i < 33; i++ {
		tooMany = append(tooMany, agentdto.BridgeToolCall{ID: "call-" + string(rune('a'+i%26)) + string(rune('0'+i/26)), Name: "get_canvas_summary", Arguments: json.RawMessage(`{}`)})
	}
	largeContent := strings.Repeat("a", 30000)
	tooLarge := make([]agentdto.BridgeToolCall, 0, 5)
	for i := 0; i < 5; i++ {
		args, _ := json.Marshal(map[string]any{"title": "大", "content": largeContent, "sourceNodeIds": []any{}})
		tooLarge = append(tooLarge, agentdto.BridgeToolCall{ID: "big-" + string(rune('a'+i)), Name: "create_text_node", Arguments: args})
	}
	cases := []struct {
		name  string
		calls []agentdto.BridgeToolCall
	}{
		{"duplicate id", []agentdto.BridgeToolCall{
			{ID: "dup", Name: "get_canvas_summary", Arguments: json.RawMessage(`{}`)},
			{ID: "dup", Name: "get_node", Arguments: json.RawMessage(`{"nodeId":"n1"}`)},
		}},
		{"invalid tool name", []agentdto.BridgeToolCall{{ID: "call-evil", Name: "system_shell", Arguments: json.RawMessage(`{}`)}}},
		{"empty id", []agentdto.BridgeToolCall{{ID: "", Name: "get_canvas_summary", Arguments: json.RawMessage(`{}`)}}},
		{"too many calls", tooMany},
		{"total arguments output limit", tooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ports, _, _, canvas, media, _ := newTestPorts()
			ports.Execution.ModelStep = modelToolRequest(tc.calls)
			_, svc := newTestService(t, ports)
			insertActiveRun(t, svc, nil)
			ctx := context.Background()
			resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
			if err != nil {
				t.Fatal(err)
			}
			if resp.ErrorCode != "invalid_tool_calls" || len(resp.ToolCalls) != 0 {
				t.Fatalf("整步结构错误必须拒绝且不返回工具调用: %+v", resp)
			}
			calls, err := svc.store.ListToolCallsByRun(ctx, testRunID)
			if err != nil || len(calls) != 0 {
				t.Fatalf("整步拒绝不得登记工具调用副作用: calls=%d err=%v", len(calls), err)
			}
			if len(findEventPayload(t, svc, testRunID, agentdto.EventToolStarted)) != 0 || len(findEventPayload(t, svc, testRunID, agentdto.EventToolFailed)) != 0 {
				t.Fatal("整步拒绝不得产生工具事件")
			}
			if canvas.applyCount() != 0 || len(media.requests) != 0 {
				t.Fatalf("整步拒绝不得写画布或创建任务: apply=%d media=%d", canvas.applyCount(), len(media.requests))
			}
		})
	}
}

func TestHandleModelMixedBatchPrewritesPerCallReceiptsAndReplays(t *testing.T) {
	secretArgs := `{"secret":"TOP_SECRET_VALUE", broken`
	bigContent := strings.Repeat("长", 11000) // > 32000 字节且 < 单步总量上限
	bigArgs, _ := json.Marshal(map[string]any{"title": "大纲", "content": bigContent, "sourceNodeIds": []any{}})
	ports, _, _, canvas, media, _ := newTestPorts()
	modelStep := modelToolRequest([]agentdto.BridgeToolCall{
		{ID: "bad-json", Name: "get_node", ArgumentsRaw: secretArgs, ArgumentsError: "invalid_json"},
		{ID: "bad-long", Name: "create_text_node", Arguments: bigArgs},
		{ID: "ok-summary", Name: "get_canvas_summary", Arguments: json.RawMessage(`{}`)},
	})
	ports.Execution.ModelStep = modelStep
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()

	resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
	if err != nil {
		t.Fatal(err)
	}
	if resp.ErrorCode != "" || len(resp.ToolCalls) != 3 {
		t.Fatalf("混合批次应交付全部原生调用身份: %+v", resp)
	}
	byID := map[string]agentdto.BridgeToolCall{}
	for _, call := range resp.ToolCalls {
		byID[call.ID] = call
	}
	if bad := byID["bad-json"]; bad.ArgumentsError != "invalid_json" || bad.ArgumentsDigest == "" || len(bad.Arguments) != 0 {
		t.Fatalf("非法 JSON 调用必须保留解析错误与摘要且不得当空对象: %+v", bad)
	}
	if bad := byID["bad-long"]; bad.ArgumentsError != "too_long" || bad.ArgumentsDigest == "" || len(bad.Arguments) != 0 {
		t.Fatalf("超限参数调用必须保留 too_long 与摘要: %+v", bad)
	}
	if ok := byID["ok-summary"]; ok.ArgumentsError != "" || string(ok.Arguments) != `{}` {
		t.Fatalf("合法兄弟调用应保留参数原样: %+v", ok)
	}

	// 参数错误项在交付 Pi 前已持久化为绑定原 callId 的失败回执，合法兄弟项尚未执行。
	badCall, found, getErr := svc.store.GetToolCall(ctx, testRunID, "bad-json")
	if getErr != nil || !found || badCall == nil || badCall.Status != agentdto.ToolStatusFailed {
		t.Fatalf("预写失败回执缺失: %+v found=%v err=%v", badCall, found, getErr)
	}
	var receipt map[string]any
	if err := json.Unmarshal([]byte(badCall.ResultJSON), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt["ok"] != false || receipt["reason"] != agentdto.InvalidArgumentsReason || receipt["taskSubmitted"] != false ||
		receipt["code"] != "invalid_arguments" || receipt["errorClass"] != agentdto.ErrorClassInvalidArguments ||
		receipt["requiredAction"] != agentdto.RequiredActionFixArguments || receipt["callId"] != "bad-json" ||
		receipt["field"] != "arguments" || receipt["issue"] != "invalid_json" {
		t.Fatalf("参数纠偏回执字段不完整: %+v", receipt)
	}
	if strings.Contains(badCall.ResultJSON, "TOP_SECRET_VALUE") {
		t.Fatal("错误回执不得回显敏感原始参数值")
	}
	schema, _ := receipt["parameters"].(map[string]any)
	if schema == nil || schema["type"] != "object" {
		t.Fatalf("暴露工具回执应仅附带本轮工具参数契约: %+v", receipt["parameters"])
	}
	if _, hasCallId := receipt["callId"]; !hasCallId {
		t.Fatal("回执必须绑定原 callId")
	}
	longCall, found, _ := svc.store.GetToolCall(ctx, testRunID, "bad-long")
	if !found || longCall == nil || longCall.Status != agentdto.ToolStatusFailed {
		t.Fatalf("超限调用预写回执缺失: %+v", longCall)
	}
	if _, found, _ := svc.store.GetToolCall(ctx, testRunID, "ok-summary"); found {
		t.Fatal("合法兄弟调用必须在预检阶段保持未执行")
	}
	if canvas.applyCount() != 0 || len(media.requests) != 0 {
		t.Fatalf("参数错误项不得写画布或建任务: apply=%d media=%d", canvas.applyCount(), len(media.requests))
	}

	// Pi 校验回调只回放同一回执，不替换成笼统错误、不重复计数、不追加事件。
	failedBefore := len(findEventPayload(t, svc, testRunID, agentdto.EventToolFailed))
	validation, err := svc.HandleToolValidation(ctx, testFence(testRunID), agentdto.BridgeToolValidationRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "bad-json", Name: "get_node",
		ArgumentsError: "invalid_json", ArgumentsDigest: byID["bad-json"].ArgumentsDigest, Code: "tool_validation_failed",
	})
	if err != nil {
		t.Fatal(err)
	}
	if validation.Details["reason"] != agentdto.InvalidArgumentsReason || validation.Details["taskSubmitted"] != false || validation.Details["groupId"] != receipt["groupId"] || validation.Details["attempt"] != receipt["attempt"] {
		t.Fatalf("校验回调未回放同一回执: %+v want=%+v", validation.Details, receipt)
	}
	if got := len(findEventPayload(t, svc, testRunID, agentdto.EventToolFailed)); got != failedBefore {
		t.Fatalf("重复校验回调不得追加失败事件: want=%d got=%d", failedBefore, got)
	}
	conflict, err := svc.HandleToolValidation(ctx, testFence(testRunID), agentdto.BridgeToolValidationRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "bad-json", Name: "get_node",
		ArgumentsError: "invalid_json", ArgumentsDigest: strings.Repeat("0", 64), Code: "tool_validation_failed",
	})
	if err != nil || conflict.Details["code"] != "idempotency_key_conflict" {
		t.Fatalf("同键异参（不同参数摘要）必须拒绝: %+v err=%v", conflict.Details, err)
	}

	// 合法兄弟调用执行一次；再次回调返回同一回执不重复执行。
	first, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "ok-summary", Name: "get_canvas_summary", Arguments: json.RawMessage(`{}`),
	})
	if err != nil || first.IsError || first.Details["ok"] != true {
		t.Fatalf("合法兄弟调用执行失败: %+v err=%v", first.Details, err)
	}
	replay, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "ok-summary", Name: "get_canvas_summary", Arguments: json.RawMessage(`{}`),
	})
	if err != nil || replay.IsError || len(findEventPayload(t, svc, testRunID, agentdto.EventToolCompleted)) != 1 {
		t.Fatalf("合法调用重放应只执行一次: %+v err=%v events=%d", replay.Details, err, len(findEventPayload(t, svc, testRunID, agentdto.EventToolCompleted)))
	}
	// 超限项回放预写回执。
	replayLong, err := svc.HandleToolValidation(ctx, testFence(testRunID), agentdto.BridgeToolValidationRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "bad-long", Name: "create_text_node",
		ArgumentsError: "too_long", ArgumentsDigest: byID["bad-long"].ArgumentsDigest, Code: "tool_validation_failed",
	})
	if err != nil || replayLong.Details["reason"] != agentdto.InvalidArgumentsReason || replayLong.Details["issue"] != "too_long" || canvas.applyCount() != 0 {
		t.Fatalf("超限调用应直接回放预写回执: %+v err=%v apply=%d", replayLong.Details, err, canvas.applyCount())
	}
	// 合法兄弟调用已成功后再用同 callId 提交不同参数/工具：拒绝原键异参，不重新执行、不追加完成事件。
	toolConflict, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "ok-summary", Name: "get_canvas_summary", Arguments: json.RawMessage(`{"changed":true}`),
	})
	if err != nil || toolConflict.Details["code"] != "idempotency_key_conflict" || toolConflict.Details["ok"] != false {
		t.Fatalf("同 callId 异参必须拒绝: %+v err=%v", toolConflict.Details, err)
	}
	if got := len(findEventPayload(t, svc, testRunID, agentdto.EventToolCompleted)); got != 1 {
		t.Fatalf("同 callId 异参不得重复完成或追加事件: events=%d", got)
	}
}

func TestHandleModelPolicyRejectionNoSchemaLeakAndNotCountedAsArgumentCorrection(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	policy := &fakeToolPolicyPort{}
	policy.setPolicyTagged(2, "get_node")
	ports.Governance.ToolPolicy = policy
	modelStep := modelToolRequest([]agentdto.BridgeToolCall{
		{ID: "disabled-call", Name: "get_node", Arguments: json.RawMessage(`{"nodeId":"n1"}`)},
		{ID: "condition-call", Name: "analyze_video", Arguments: json.RawMessage(`{"nodeId":"v1","question":"画面"}`)},
	})
	ports.Execution.ModelStep = modelStep
	_, svc := newPolicyTestService(t, ports, nil, nil)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
	if err != nil || resp.ErrorCode != "" || len(resp.ToolCalls) != 2 {
		t.Fatalf("策略拒绝不应阻断整批身份交付: %+v err=%v", resp, err)
	}
	for _, id := range []string{"disabled-call", "condition-call"} {
		call, found, _ := svc.store.GetToolCall(ctx, testRunID, id)
		if !found || call == nil || call.Status != agentdto.ToolStatusFailed {
			t.Fatalf("策略拒绝应持久化失败回执: %s %+v", id, call)
		}
		var result map[string]any
		_ = json.Unmarshal([]byte(call.ResultJSON), &result)
		if _, leaked := result["parameters"]; leaked {
			t.Fatalf("策略拒绝不得泄露未暴露工具 schema: %+v", result)
		}
		if result["taskSubmitted"] != false {
			t.Fatalf("策略拒绝应明确未提交: %+v", result)
		}
	}
	run, _, _ := svc.store.GetRun(ctx, testRunID)
	state, _ := parseRunState(run.StateJSON)
	if state.InvalidArgumentSteps != 0 || state.StepHadInvalidArguments {
		t.Fatalf("权限/策略拒绝不得进入参数纠偏计数: %+v", state)
	}
	if canvas.applyCount() != 0 {
		t.Fatal("策略拒绝不得写画布")
	}
}

func TestHandleModelBoundedArgumentCorrectionPersistsAcrossRestartAndResetsOnValidBatch(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	modelStep := &fakeModelStep{}
	ports.Execution.ModelStep = modelStep
	db, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	invalidStep := func(callID string) {
		modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
			return agentdto.ModelStepResult{TaskID: "task-" + callID, ToolCalls: []agentdto.BridgeToolCall{
				{ID: callID, Name: "get_node", ArgumentsRaw: `{"nodeId":`, ArgumentsError: "invalid_json"},
			}}, nil
		}
	}
	invalidStep("bad-1")
	first, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
	if err != nil || first.ErrorCode != "" {
		t.Fatalf("第 1 批参数错误应允许纠正: %+v err=%v", first, err)
	}
	invalidStep("bad-2")
	second, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
	if err != nil || second.ErrorCode != "" {
		t.Fatalf("第 2 批参数错误应允许纠正: %+v err=%v", second, err)
	}
	// 模拟进程重启：同一数据库新 Service 读取持久化计数继续约束。
	restarted := NewService(db, ports, Config{
		InstanceID: "test-instance-2", LeaseTTL: 5 * time.Second, LeaseHeartbeat: time.Second,
		RecoveryInterval: time.Second, CleanupInterval: time.Second, RunRetention: 24 * time.Hour, RunTimeout: 30 * time.Second,
	}, nil, nil)
	t.Cleanup(func() { restarted.Close(time.Second) })
	invalidStep("bad-3")
	third, err := restarted.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
	if err != nil || third.ErrorCode != "" || len(third.ToolCalls) != 1 {
		t.Fatalf("第 3 批参数错误仍应在纠偏上限内: %+v err=%v", third, err)
	}
	run, _, _ := restarted.store.GetRun(ctx, testRunID)
	state, _ := parseRunState(run.StateJSON)
	if state.InvalidArgumentSteps != 3 || !state.StepHadInvalidArguments {
		t.Fatalf("连续 3 批参数错误计数错误: %+v", state)
	}
	// 第 4 批仍错：停止自动纠偏、明确报告、整批零工具执行；错误回执仍保留审计。
	invalidStep("bad-4")
	fourth, err := restarted.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
	if err != nil || fourth.ErrorCode != "tool_arguments_correction_exhausted" || len(fourth.ToolCalls) != 0 {
		t.Fatalf("第 4 批仍错必须停止纠偏并明确报告: %+v err=%v", fourth, err)
	}
	if canvas.applyCount() != 0 || len(media.requests) != 0 {
		t.Fatal("参数纠偏停止不得产生工具业务副作用")
	}
	// 纠偏耗尽后不再发起新的模型步。
	modelCallsBefore := len(modelStep.snapshot())
	blocked, err := restarted.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
	if err != nil || blocked.ErrorCode != "tool_arguments_correction_exhausted" || len(modelStep.snapshot()) != modelCallsBefore {
		t.Fatalf("纠偏耗尽后不得继续调用模型: %+v calls=%d", blocked, len(modelStep.snapshot()))
	}
}

func TestHandleModelValidBatchResetsCorrectionCounter(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	modelStep := &fakeModelStep{}
	ports.Execution.ModelStep = modelStep
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	invalid := func(callID string) {
		modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
			return agentdto.ModelStepResult{TaskID: "task-" + callID, ToolCalls: []agentdto.BridgeToolCall{
				{ID: callID, Name: "get_node", ArgumentsRaw: `{"nodeId":`, ArgumentsError: "invalid_json"},
			}}, nil
		}
	}
	invalid("bad-a")
	if resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID}); err != nil || resp.ErrorCode != "" {
		t.Fatalf("第 1 批失败: %+v %v", resp, err)
	}
	invalid("bad-b")
	if resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID}); err != nil || resp.ErrorCode != "" {
		t.Fatalf("第 2 批失败: %+v %v", resp, err)
	}
	// 完整有效批次：模型返回合法 get_node；Pi 执行成功使工具纠偏组 resolved。
	modelStep.execute = func(input agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
		return agentdto.ModelStepResult{TaskID: "task-valid", ToolCalls: []agentdto.BridgeToolCall{
			{ID: "valid-node", Name: "get_node", Arguments: json.RawMessage(`{"nodeId":"n1"}`)},
		}}, nil
	}
	if resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID}); err != nil || resp.ErrorCode != "" {
		t.Fatalf("合法批次失败: %+v %v", resp, err)
	}
	if executed, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{ProtocolVersion: 1, RunID: testRunID, CallID: "valid-node", Name: "get_node", Arguments: json.RawMessage(`{"nodeId":"n1"}`)}); err != nil || executed.IsError {
		t.Fatalf("合法工具执行失败: %+v %v", executed.Details, err)
	}
	// 下一模型步开始清零连续计数；再次出错从第 1 批重新计数而不立即耗尽。
	invalid("bad-c")
	if resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID}); err != nil || resp.ErrorCode != "" || len(resp.ToolCalls) != 1 {
		t.Fatalf("合法批次后应重置纠偏计数: %+v %v", resp, err)
	}
	run, _, _ := svc.store.GetRun(ctx, testRunID)
	state, _ := parseRunState(run.StateJSON)
	if state.InvalidArgumentSteps != 1 || state.ToolCorrectionExhausted {
		t.Fatalf("完整有效批次后连续计数应重置为 1: %+v", state)
	}
	call, found, _ := svc.store.GetToolCall(ctx, testRunID, "bad-c")
	if !found || call == nil {
		t.Fatal("bad-c 回执缺失")
	}
	var receipt map[string]any
	_ = json.Unmarshal([]byte(call.ResultJSON), &receipt)
	if attemptValue, ok := intValue(receipt["attempt"]); receipt["attempt"] != nil && (!ok || attemptValue != 1) || receipt["correctionStatus"] != "correcting" {
		t.Fatalf("重置后工具纠正计数应从 1 开始: %+v", receipt)
	}
}

func TestHandleModelSameBatchMultipleArgumentErrorsCountOnceAndPermissionRejectNotCounted(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	modelStep := modelToolRequest([]agentdto.BridgeToolCall{
		{ID: "same-1", Name: "get_node", ArgumentsRaw: `{bad`, ArgumentsError: "invalid_json"},
		{ID: "same-2", Name: "get_node", ArgumentsRaw: `[1,2]`, ArgumentsError: "not_object"},
	})
	ports.Execution.ModelStep = modelStep
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	if resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID}); err != nil || resp.ErrorCode != "" {
		t.Fatalf("同批参数错误应逐项回执: %+v %v", resp, err)
	}
	run, _, _ := svc.store.GetRun(ctx, testRunID)
	state, _ := parseRunState(run.StateJSON)
	if state.InvalidArgumentSteps != 1 {
		t.Fatalf("同批多个参数错误只计一次批次: %+v", state)
	}
	first, _, _ := svc.store.GetToolCall(ctx, testRunID, "same-1")
	second, _, _ := svc.store.GetToolCall(ctx, testRunID, "same-2")
	var r1, r2 map[string]any
	_ = json.Unmarshal([]byte(first.ResultJSON), &r1)
	_ = json.Unmarshal([]byte(second.ResultJSON), &r2)
	if r1["correctionStatus"] != "correcting" || r2["correctionStatus"] != "correcting" {
		t.Fatalf("同批同工具多个错误只计一次: %+v %+v", r1, r2)
	}
	if a1, _ := intValue(r1["attempt"]); a1 != 1 {
		t.Fatalf("同批第一个错误 attempt 应为 1: %+v", r1)
	}
	if a2, _ := intValue(r2["attempt"]); a2 != 1 {
		t.Fatalf("同批第二个错误 attempt 不应递增: %+v", r2)
	}

	// 只读权限拒绝不进入参数纠偏循环。
	ports2, _, _, _, _, _ := newTestPorts()
	ports2.Execution.ModelStep = &fakeModelStep{}
	_, roSvc := newTestService(t, ports2)
	insertActiveRun(t, roSvc, nil)
	if _, err := roSvc.SessionAccess(ctx, "u1", agentdto.SessionPermission{ProjectID: "p1", ConversationID: "c1", Mode: "read_only"}, true); err != nil {
		t.Fatal(err)
	}
	readOnly, err := roSvc.HandleToolValidation(ctx, testFence(testRunID), agentdto.BridgeToolValidationRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "ro-write", Name: "update_node",
		Arguments: json.RawMessage(`{"nodeId":"n1","title":"x"}`), Code: "tool_validation_failed",
		Issues: []agentdto.ToolValidationIssue{{Field: "title", Issue: "missing_required"}},
	})
	if err != nil || readOnly.Details["code"] != "read_only" {
		t.Fatalf("只读会话应返回权限拒绝: %+v %v", readOnly.Details, err)
	}
	roRun, _, _ := roSvc.store.GetRun(ctx, testRunID)
	roState, _ := parseRunState(roRun.StateJSON)
	if roState.InvalidArgumentSteps != 0 || roState.StepHadInvalidArguments {
		t.Fatalf("权限拒绝不得进入参数纠偏计数: %+v", roState)
	}
}

func TestHandleModelVisionUnsupportedRejectsImageInput(t *testing.T) {
	ports, modelStep, catalog, _, _, _ := newTestPorts()
	catalog.resolve = func(selection agentdto.ModelSelection, _ []string) (agentdto.ResolvedModelInfo, error) {
		info := defaultResolvedModel(selection)
		info.SupportsImages = false
		return info, nil
	}
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID,
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":[{"type":"text","text":"看图"},{"type":"image","data":"aGVsbG8=","mimeType":"image/png"}]}`)},
	})
	if err != nil || resp.ErrorCode != "vision_not_supported" || len(modelStep.snapshot()) != 0 {
		t.Fatalf("不支持视觉的模型不得默默丢图: resp=%+v calls=%d err=%v", resp, len(modelStep.snapshot()), err)
	}

	ports2, modelStep2, catalog2, _, _, _ := newTestPorts()
	catalog2.resolve = func(selection agentdto.ModelSelection, _ []string) (agentdto.ResolvedModelInfo, error) {
		info := defaultResolvedModel(selection)
		info.SupportsImages = true
		return info, nil
	}
	_, visionSvc := newTestService(t, ports2)
	insertActiveRun(t, visionSvc, func(run *agentdto.AgentRun) {
		state, _ := parseRunState(run.StateJSON)
		state.Model.SupportsImages = true
		run.StateJSON = encodeRunState(state)
	})
	resp, err = visionSvc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID,
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":[{"type":"text","text":"看图"},{"type":"image","data":"aGVsbG8=","mimeType":"image/png"}]}`)},
	})
	if err != nil || resp.ErrorCode != "" || len(modelStep2.snapshot()) != 1 {
		t.Fatalf("支持视觉的模型应正常执行: resp=%+v calls=%d err=%v", resp, len(modelStep2.snapshot()), err)
	}
}

func TestWorkAgentStateUpdateVersionNodeOwnershipAndReadBack(t *testing.T) {
	ports, _, _, _, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	read := func() agentdto.WorkSnapshot {
		out, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: "c1"}, "read")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	current := read()
	updated, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{
		Project: "p1", Conversation: "c1", Version: current.Version,
		AgentState: map[string]any{"phase": "script", "brief": "短片", "targetDurationSeconds": 30.0, "approvedNodeIds": []any{"n1"}},
	}, "propose")
	if err != nil || updated.Version != current.Version+1 || updated.AgentState["phase"] != "script" {
		t.Fatalf("会话状态更新失败: %+v err=%v", updated, err)
	}
	if got := read(); got.AgentState["brief"] != "短片" || got.AgentState["phase"] != "script" {
		t.Fatalf("状态读取不一致: %+v", got.AgentState)
	}
	if _, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{
		Project: "p1", Conversation: "c1", Version: current.Version, AgentState: map[string]any{"phase": "video"},
	}, "propose"); err == nil {
		t.Fatal("旧版本覆盖必须拒绝")
	}
	if _, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{
		Project: "p1", Conversation: "c1", Version: updated.Version, AgentState: map[string]any{"phase": "video", "referenceNodeIds": []any{"missing-node"}},
	}, "propose"); err == nil {
		t.Fatal("引用不存在节点必须拒绝")
	}
	if _, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{
		Project: "p1", Conversation: "c1", Version: updated.Version, AgentState: map[string]any{"phase": "bad-phase"},
	}, "propose"); err == nil {
		t.Fatal("非法 phase 必须拒绝")
	}
	if len(media.requests) != 0 {
		t.Fatal("状态更新不得触发付费")
	}
}

func TestQueryToolTaskFactsAndRecoverableMediaFields(t *testing.T) {
	ports, _, _, canvas, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	canvas.mu.Lock()
	canvas.project.Nodes[0]["metadata"].(map[string]any)["taskId"] = "task-q"
	canvas.mu.Unlock()
	media.getResult = &agentdto.MediaTaskResult{
		TaskID: "task-q", Status: "running", Stage: "generating", Progress: 42, CanRecoverMedia: true,
		Result:    map[string]any{"media": []any{map[string]any{"content": "/api/resources/asset-1/file", "assetId": "asset-1", "mimeType": "image/png"}}},
		TaskFacts: map[string]any{"canRetry": true},
	}
	result, err := svc.QueryPlatformTool(ctx, "u1", agentdto.PlatformQuery{
		ProjectID: "p1", ConversationID: "c1", Execution: "external-mcp", CallID: "q-task", Name: "get_generation_task", Args: map[string]any{"nodeId": "n1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result["ok"] != true || result["progress"] != 42 || result["stage"] != "generating" || result["canRecoverMedia"] != true || result["mediaUrl"] != "/api/resources/asset-1/file" || result["assetId"] != "asset-1" {
		t.Fatalf("工具事实投影缺失: %+v", result)
	}
}

func TestHandleModelRejectsModelWithoutNativeToolCapability(t *testing.T) {
	ports, modelStep, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		state, _ := parseRunState(run.StateJSON)
		state.Model.SupportsNativeTools = false
		run.StateJSON = encodeRunState(state)
	})
	resp, err := svc.HandleModel(context.Background(), testFence(testRunID), agentdto.BridgeModelRequest{ProtocolVersion: 1, RunID: testRunID})
	if err != nil || resp.ErrorCode != "model_tools_not_supported" || len(modelStep.snapshot()) != 0 {
		t.Fatalf("不支持原生工具的模型应在模型步准入拒绝: resp=%+v calls=%d err=%v", resp, len(modelStep.snapshot()), err)
	}
}
