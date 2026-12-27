package application

import (
	"context"
	"encoding/json"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

// TestHandleModelForbidsRetryWhenDirectTextStepSubmittedOrUncertain 验证 HIGH-05：
// DirectTextStep 已发往上游（taskSubmitted=true / canRetry=false / billing=uncertain）时，
// 即使 ErrorCode 属于可重试类别（如 step_timeout），也严禁换幂等键进入下一轮循环重发。
func TestHandleModelForbidsRetryWhenDirectTextStepSubmittedOrUncertain(t *testing.T) {
	t.Run("submitted_uncertain_never_retries", func(t *testing.T) {
		ports, modelStep, _, _, _, _ := newTestPorts()
		modelStep.execute = func(input agentdto.ModelStepInput, _ func(kind, delta string)) (agentdto.ModelStepResult, error) {
			return agentdto.ModelStepResult{
				ErrorCode: "step_timeout",
				Error:     "单步模型调用超时",
				Retryable: true,
				TaskID:    "bo-uncertain-1",
				Billing:   map[string]any{"orderId": "bo-uncertain-1", "status": "uncertain"},
				TaskFacts: map[string]any{
					"code":              "step_timeout",
					"submissionOutcome": "unknown",
					"taskSubmitted":     true,
					"canRetry":          false,
				},
			}, nil
		}
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		resp, err := svc.HandleModel(context.Background(), testFence(testRunID), agentdto.BridgeModelRequest{
			ProtocolVersion: 1, RunID: testRunID,
			Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"执行模型步"}`)},
		})
		if err != nil {
			t.Fatal(err)
		}
		if resp.ErrorCode != "step_timeout" || resp.Retryable {
			t.Fatalf("uncertain step must stop immediately with Retryable=false, got %+v", resp)
		}
		if calls := modelStep.snapshot(); len(calls) != 1 {
			t.Fatalf("uncertain submitted step must never retry with new idempotency key, got %d calls", len(calls))
		}
	})

	t.Run("not_submitted_canRetry_false_never_retries", func(t *testing.T) {
		ports, modelStep, _, _, _, _ := newTestPorts()
		modelStep.execute = func(input agentdto.ModelStepInput, _ func(kind, delta string)) (agentdto.ModelStepResult, error) {
			return agentdto.ModelStepResult{
				ErrorCode: "step_timeout",
				Error:     "上游超时",
				Retryable: true,
				TaskFacts: map[string]any{
					"submissionOutcome": "not_submitted",
					"taskSubmitted":     false,
					"canRetry":          false,
				},
			}, nil
		}
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		resp, err := svc.HandleModel(context.Background(), testFence(testRunID), agentdto.BridgeModelRequest{
			ProtocolVersion: 1, RunID: testRunID,
		})
		if err != nil {
			t.Fatal(err)
		}
		if resp.Retryable {
			t.Fatalf("canRetry=false must not be retryable: %+v", resp)
		}
		if calls := modelStep.snapshot(); len(calls) != 1 {
			t.Fatalf("canRetry=false must only attempt once, got %d calls", len(calls))
		}
	})

	t.Run("confirmed_not_submitted_canRetry_true_allows_retry", func(t *testing.T) {
		ports, modelStep, _, _, _, _ := newTestPorts()
		attempt := 0
		modelStep.execute = func(input agentdto.ModelStepInput, _ func(kind, delta string)) (agentdto.ModelStepResult, error) {
			attempt++
			if attempt == 1 {
				return agentdto.ModelStepResult{
					ErrorCode: "step_timeout",
					Error:     "连接前超时",
					Retryable: true,
					Billing:   map[string]any{"orderId": "bo-refunded-1", "status": "refunded"},
					TaskFacts: map[string]any{
						"submissionOutcome": "not_submitted",
						"taskSubmitted":     false,
						"canRetry":          true,
					},
				}, nil
			}
			return agentdto.ModelStepResult{Text: "重试成功"}, nil
		}
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		resp, err := svc.HandleModel(context.Background(), testFence(testRunID), agentdto.BridgeModelRequest{
			ProtocolVersion: 1, RunID: testRunID,
		})
		if err != nil || resp.ErrorCode != "" || resp.Text != "重试成功" {
			t.Fatalf("confirmed not_submitted step should allow retry, got %+v err=%v", resp, err)
		}
		if calls := modelStep.snapshot(); len(calls) != 2 {
			t.Fatalf("expected 2 attempts, got %d", len(calls))
		}
	})
}
