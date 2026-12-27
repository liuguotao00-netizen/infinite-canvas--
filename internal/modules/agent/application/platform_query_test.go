package application

import (
	"context"
	"encoding/json"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

func TestPlatformQueryServerSideReadOnlyPolicy(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	result, err := svc.QueryPlatformTool(ctx, "u1", agentdto.PlatformQuery{
		ProjectID: "p1", ConversationID: "c1", Execution: "external-mcp", CallID: "query-1",
		Name: "get_canvas_summary", SelectedNodeIDs: []string{"n1"},
	})
	if err != nil || result["ok"] != true || result["project"] == nil {
		t.Fatalf("server query failed: %+v err=%v", result, err)
	}
	selected, _ := result["selectedNodeIds"].([]string)
	if len(selected) != 1 || selected[0] != "n1" {
		t.Fatalf("selected node ids must come from validated query: %+v", result["selectedNodeIds"])
	}
	for _, name := range []string{"create_text_node", "generate_image", "read_skill_file", "unknown_tool"} {
		if _, err := svc.QueryPlatformTool(ctx, "u1", agentdto.PlatformQuery{
			ProjectID: "p1", ConversationID: "c1", Execution: "external-mcp", CallID: "query-" + name, Name: name, Args: map[string]any{},
		}); err == nil {
			t.Fatalf("platform query must reject %s", name)
		}
	}
}

func TestBridgeRejectsMissingProtocolVersion(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	ctx := context.Background()
	modelResp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{RunID: testRunID})
	if err != nil || modelResp.ErrorCode != "protocol_version_mismatch" {
		t.Fatalf("missing protocol version must be rejected for model: %+v %v", modelResp, err)
	}
	toolResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{RunID: testRunID, CallID: "old-proto", Name: "get_node", Arguments: json.RawMessage(`{"nodeId":"n1"}`)})
	if err != nil || toolResp.Details["code"] != "protocol_version_mismatch" {
		t.Fatalf("missing protocol version must be rejected for tool: %+v %v", toolResp, err)
	}
	if err := svc.HandleEvent(ctx, testFence(testRunID), agentdto.BridgeEventRequest{RunID: testRunID, Event: json.RawMessage(`{"type":"agent_start"}`)}); err == nil {
		t.Fatal("missing protocol version must be rejected for event")
	}
}
