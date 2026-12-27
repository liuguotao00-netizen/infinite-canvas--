package application

import (
	"encoding/json"
	"strings"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

func TestGatewayContextBudgetProtectsLatestTurn(t *testing.T) {
	for _, oversized := range []bool{false, true} {
		name := "drop complete older turn"
		if oversized {
			name = "stop before sending oversized latest turn"
		}
		t.Run(name, func(t *testing.T) {
			ports, model, _, _, _, _ := newTestPorts()
			_, svc := newTestService(t, ports)
			insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
				state, err := parseRunState(run.StateJSON)
				if err != nil {
					t.Fatal(err)
				}
				state.Model.ContextWindow = 16384
				state.Model.MaxTokens = 2048
				run.StateJSON = encodeRunState(state)
			})
			latest := "latest-user"
			if oversized {
				// 64,000 ASCII 字符约 16,000 tokens，超过 16,384 - 2,048 可用预算。
				latest += strings.Repeat("x", 64000)
			}
			resp, err := svc.HandleModel(t.Context(), testFence(testRunID), agentdto.BridgeModelRequest{
				ProtocolVersion: 1, RunID: testRunID,
				Tools: []map[string]any{{"type": "function", "function": map[string]any{"name": "get_node"}}},
				Messages: []json.RawMessage{
					json.RawMessage(`{"role":"user","content":"old-user` + strings.Repeat("a", 64000) + `"}`),
					json.RawMessage(`{"role":"assistant","content":[{"type":"toolCall","id":"old-call","name":"get_node","arguments":{"nodeId":"n1"}}]}`),
					json.RawMessage(`{"role":"toolResult","toolName":"get_node","toolCallId":"old-call","content":"old-receipt"}`),
					json.RawMessage(`{"role":"user","content":"` + latest + `"}`),
					json.RawMessage(`{"role":"assistant","content":[{"type":"toolCall","id":"latest-call","name":"get_node","arguments":{"nodeId":"n1"}}]}`),
					json.RawMessage(`{"role":"toolResult","toolName":"get_node","toolCallId":"latest-call","content":"latest-receipt"}`),
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			calls := model.snapshot()
			if oversized {
				if resp.ErrorCode != "context_budget_exceeded" || len(calls) != 0 {
					t.Fatalf("超限后仍发起调用: code=%s calls=%d", resp.ErrorCode, len(calls))
				}
				return
			}
			if len(calls) != 1 {
				t.Fatalf("模型调用次数=%d, code=%s", len(calls), resp.ErrorCode)
			}
			data, err := json.Marshal(calls[0].Messages)
			if err != nil {
				t.Fatal(err)
			}
			text := string(data)
			if strings.Contains(text, "old-") || !strings.Contains(text, latest) || strings.Count(text, "latest-call") < 2 || !strings.Contains(text, "latest-receipt") {
				t.Fatalf("调用与回执未完整成对保留: %.500s", text)
			}
		})
	}
}
