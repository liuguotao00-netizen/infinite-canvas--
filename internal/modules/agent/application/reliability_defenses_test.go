package application

import (
	"context"
	"encoding/json"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
)

func TestHandleModelEmptyOutputBoostsBudgetWhileTimeoutDoesNot(t *testing.T) {
	for _, tc := range []struct {
		name            string
		firstCode       string
		firstErr        string
		wantSecondBoost bool
	}{
		{name: "empty_output_boosts_budget", firstCode: "empty_output", firstErr: "模型没有返回内容", wantSecondBoost: true},
		{name: "step_timeout_forbids_boost", firstCode: "step_timeout", firstErr: "单步超时", wantSecondBoost: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ports, model, _, _, _, _ := newTestPorts()
			callCount := 0
			model.executeCtx = func(_ context.Context, _ agentdto.ModelStepInput, _ func(string, string)) (agentdto.ModelStepResult, error) {
				callCount++
				if callCount == 1 {
					return agentdto.ModelStepResult{ErrorCode: tc.firstCode, Error: tc.firstErr, Retryable: true}, nil
				}
				return agentdto.ModelStepResult{Text: "已恢复完成"}, nil
			}
			_, svc := newTestService(t, ports)
			insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
				state, err := parseRunState(run.StateJSON)
				if err != nil {
					t.Fatal(err)
				}
				state.UserThinkingLevel = "high"
				state.ThinkingLevel = "high"
				state.Model.SupportsThinking = true
				state.Model.ThinkingLevels = []string{"off", "high"}
				state.Model.ThinkingDefault = "high"
				run.StateJSON = encodeRunState(state)
			})

			resp, err := svc.HandleModel(t.Context(), testFence(testRunID), agentdto.BridgeModelRequest{
				ProtocolVersion: 1,
				RunID:           testRunID,
				Messages:        []json.RawMessage{json.RawMessage(`{"role":"user","content":"继续生成"}`)},
			})
			if err != nil {
				t.Fatalf("HandleModel error: %v", err)
			}
			if resp.Text != "已恢复完成" {
				t.Fatalf("expected recovered reply, got %+v", resp)
			}
			calls := model.snapshot()
			if len(calls) != 2 {
				t.Fatalf("expected 2 attempts, got %d", len(calls))
			}
			if calls[0].BoostOutputBudget {
				t.Fatalf("first attempt must not boost output budget")
			}
			if calls[1].ThinkingLevel != "off" {
				t.Fatalf("second attempt should downgrade thinking to off, got %q", calls[1].ThinkingLevel)
			}
			if calls[1].BoostOutputBudget != tc.wantSecondBoost {
				t.Fatalf("second attempt BoostOutputBudget=%v, want %v", calls[1].BoostOutputBudget, tc.wantSecondBoost)
			}
			events, listErr := svc.store.ListEventsAfter(t.Context(), testRunID, 0, 50)
			if listErr != nil {
				t.Fatalf("list events failed: %v", listErr)
			}
			foundRetryEvent := false
			for _, evt := range events {
				if evt.Kind != agentdto.EventModelRetry {
					continue
				}
				var payload agentdto.ModelRetryPayload
				if unmarshalErr := json.Unmarshal([]byte(evt.PayloadJSON), &payload); unmarshalErr != nil {
					t.Fatalf("unmarshal model_retry payload: %v", unmarshalErr)
				}
				foundRetryEvent = true
				if payload.BoostOutputBudget != tc.wantSecondBoost {
					t.Fatalf("model_retry event BoostOutputBudget=%v, want %v", payload.BoostOutputBudget, tc.wantSecondBoost)
				}
			}
			if !foundRetryEvent {
				t.Fatalf("expected EventModelRetry to be emitted")
			}
		})
	}
}

func TestApplyCorrectionInStateEmitsRecoveredAndPreventsReadOnlyBypass(t *testing.T) {
	svc := &Service{}
	state := &runState{Step: 1}

	// Step 1：patch_node 参数报错，计数 1。
	failResult := map[string]any{"ok": false, "code": "invalid_arguments", "message": "缺少 nodeId"}
	failClass := agentservice.ClassifyToolResult(failResult)
	failClass.Correctable = true
	groupID, attempt, _, status := svc.applyCorrectionInState(state, "run-1", "patch_node", "call-1", failClass, failResult)
	if groupID == "" || attempt != 1 || status != "correcting" {
		t.Fatalf("expected correcting attempt 1, got group=%q attempt=%d status=%q", groupID, attempt, status)
	}
	if state.InvalidArgumentSteps != 1 || state.TotalCorrectionSteps != 1 {
		t.Fatalf("expected invalid=1 total=1, got invalid=%d total=%d", state.InvalidArgumentSteps, state.TotalCorrectionSteps)
	}

	// Step 2：穿插一次只读查询成功（非写工具、非恢复工具）——不应重置连续参数报错计数。
	state.Step = 2
	state.StepHadInvalidArguments = false
	state.StepHadEffectiveProgress = false
	readResult := map[string]any{"ok": true}
	readClass := agentservice.ToolClassification{Status: agentdto.ToolStatusCompleted, Outcome: agentdto.ToolOutcomeCompleted}
	svc.applyCorrectionInState(state, "run-1", "get_canvas_summary", "call-2", readClass, readResult)
	if agentservice.ShouldResetConsecutiveInvalidArgumentSteps(state.StepHadInvalidArguments, state.StepHadEffectiveProgress) {
		t.Fatalf("read-only tool step should not trigger reset of consecutive invalid steps")
	}

	// Step 3：patch_node 修正成功，应输出 correctionStatus=recovered 并标记有效进展。
	state.Step = 3
	okResult := map[string]any{"ok": true, "nodeId": "n1"}
	okClass := agentservice.ToolClassification{Status: agentdto.ToolStatusCompleted, Outcome: agentdto.ToolOutcomeCompleted}
	recGroup, recAttempt, _, recStatus := svc.applyCorrectionInState(state, "run-1", "patch_node", "call-3", okClass, okResult)
	if recGroup != groupID || recAttempt != 1 || recStatus != "recovered" {
		t.Fatalf("expected recovered after 1 attempt, got group=%q attempt=%d status=%q", recGroup, recAttempt, recStatus)
	}
	if okResult["correctionStatus"] != "recovered" || okResult["recoveredAfterAttempt"] != 1 || okResult["attempt"] != 1 {
		t.Fatalf("expected recovered metadata in tool result, got %+v", okResult)
	}
	if !state.StepHadEffectiveProgress {
		t.Fatalf("expected StepHadEffectiveProgress=true after tool recovery")
	}
	completedPayload := buildToolCompletedPayload("call-3", "patch_node", okClass, okResult, &toolCorrectionMeta{
		GroupID: recGroup, Attempt: recAttempt, MaxAttempts: agentservice.MaxToolCorrectionAttempts, Status: recStatus,
	})
	if completedPayload.CorrectionStatus != "recovered" || completedPayload.GroupID != groupID || completedPayload.Attempt != 1 {
		t.Fatalf("expected ToolCompletedPayload to carry recovered correction meta, got %+v", completedPayload)
	}
}
