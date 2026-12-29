package toolgate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/modules/agent/toolcatalog"
	"mfncanvas/internal/platform/kernel"
)

func TestEvaluateAndCheckInvocation(t *testing.T) {
	policy := agentdto.ToolPolicy{
		Revision:      2,
		DisabledTools: []string{"delete_node"},
	}
	allowed, decisions := Evaluate(toolcatalog.RuntimeContext{
		EnableVideoAnalysis: false,
		MemoryEnabled:       true,
		SupportsVision:      true,
	}, policy)
	if len(allowed) == 0 {
		t.Fatal("expected allowed tools")
	}
	if decisions["delete_node"].Allowed || decisions["delete_node"].Reason != RejectReasonDisabled {
		t.Fatalf("delete_node should be disabled, got %+v", decisions["delete_node"])
	}
	if decisions["analyze_video"].Allowed || decisions["analyze_video"].Reason != RejectReasonConditionUnmet {
		t.Fatalf("analyze_video should be condition_unmet, got %+v", decisions["analyze_video"])
	}

	disabledSet := DisabledSet(policy)
	// 1) 超 32KB 参数应返回 too_long
	oversized := []byte(`{"text":"` + strings.Repeat("a", agentservice.MaxToolArgumentBytes+10) + `"}`)
	rej := CheckInvocation("create_text_node", oversized, nil, decisions, disabledSet)
	if rej == nil || rej.Issue != "too_long" || rej.Code != "invalid_arguments" {
		t.Fatalf("expected too_long rejection, got %+v", rej)
	}
	receipt := rej.ToResult("create_text_node", "call-1")
	if receipt["reason"] != agentdto.InvalidArgumentsReason || receipt["callId"] != "call-1" {
		t.Fatalf("unexpected too_long receipt: %+v", receipt)
	}

	// 2) apply_canvas_batch 包含被禁用的子工具 delete_node 应被拦截
	batchArgs := map[string]any{
		"actions": []any{
			map[string]any{"tool": "create_text_node", "arguments": map[string]any{"text": "hi"}},
			map[string]any{"tool": "delete_node", "arguments": map[string]any{"nodeId": "n1"}},
		},
	}
	batchRaw, _ := json.Marshal(batchArgs)
	rej = CheckInvocation("apply_canvas_batch", batchRaw, batchArgs, decisions, disabledSet)
	if rej == nil || rej.Code != "tool_disabled" || rej.ChildTool != "delete_node" {
		t.Fatalf("expected batch child tool_disabled rejection, got %+v", rej)
	}

	// 3) 正常调用通过
	okArgs := map[string]any{"nodeId": "n1"}
	okRaw, _ := json.Marshal(okArgs)
	if rej := CheckInvocation("get_node", okRaw, okArgs, decisions, disabledSet); rej != nil {
		t.Fatalf("unexpected rejection for allowed tool: %+v", rej)
	}
}

func TestExtractFrozenBatchChildTools(t *testing.T) {
	frozen1 := `{"actions":[{"tool":"create_text_node"},{"tool":"delete_node"},{"tool":"create_text_node"}]}`
	got := ExtractFrozenBatchChildTools(frozen1)
	if len(got) != 2 || got[0] != "create_text_node" || got[1] != "delete_node" {
		t.Fatalf("unexpected direct frozen children: %+v", got)
	}
	frozen2 := `{"tool":"apply_canvas_batch","arguments":{"actions":[{"tool":"update_node"},{"tool":"create_group"}]}}`
	got2 := ExtractFrozenBatchChildTools(frozen2)
	if len(got2) != 2 || got2[0] != "update_node" || got2[1] != "create_group" {
		t.Fatalf("unexpected wrapped frozen children: %+v", got2)
	}
	if rej := CheckBatchChildren(map[string]any{"actions": []map[string]any{{"tool": "delete_node"}}}, map[string]bool{"delete_node": true}); rej == nil || rej.ChildTool != "delete_node" {
		t.Fatalf("expected CheckBatchChildren rejection, got %+v", rej)
	}
}

func TestPlanModelToolBatchStructuralAndPerCall(t *testing.T) {
	_, decisions := Evaluate(toolcatalog.RuntimeContext{SupportsVision: true}, agentdto.ToolPolicy{
		Revision:      1,
		DisabledTools: []string{"delete_node"},
	})
	// 超 32 个调用整步拒绝
	tooMany := make([]agentdto.BridgeToolCall, agentservice.MaxToolCallsPerStep+1)
	for i := range tooMany {
		tooMany[i] = agentdto.BridgeToolCall{ID: "c", Name: "get_canvas_summary", ArgumentsRaw: "{}"}
	}
	if plan := PlanModelToolBatch(tooMany, decisions); plan.Structural == nil {
		t.Fatal("expected structural rejection for >32 calls")
	}

	// 重复 ID 整步拒绝
	dup := []agentdto.BridgeToolCall{
		{ID: "dup-1", Name: "get_canvas_summary", ArgumentsRaw: "{}"},
		{ID: "dup-1", Name: "get_canvas_summary", ArgumentsRaw: "{}"},
	}
	if plan := PlanModelToolBatch(dup, decisions); plan.Structural == nil {
		t.Fatal("expected structural rejection for duplicate IDs")
	}

	// 逐调用分类：批量子工具被禁用 + 非法 JSON
	calls := []agentdto.BridgeToolCall{
		{ID: "c1", Name: "apply_canvas_batch", ArgumentsRaw: `{"actions":[{"tool":"delete_node","arguments":{"nodeId":"n1"}}]}`},
		{ID: "c2", Name: "get_node", ArgumentsRaw: `{bad`},
		{ID: "c3", Name: "get_canvas_summary", ArgumentsRaw: `{}`},
	}
	plan := PlanModelToolBatch(calls, decisions)
	if plan.Structural != nil {
		t.Fatalf("unexpected structural failure: %+v", plan.Structural)
	}
	if plan.Calls[0].Kind != "policy" || plan.Calls[0].Code != "tool_disabled" || plan.Calls[0].ChildTool != "delete_node" {
		t.Fatalf("expected batch child policy rejection, got %+v", plan.Calls[0])
	}
	if plan.Calls[1].Kind != "parameter" || plan.Calls[1].ErrorKind != "invalid_json" {
		t.Fatalf("expected invalid_json issue, got %+v", plan.Calls[1])
	}
	if plan.Calls[2].Kind != "" {
		t.Fatalf("expected clean call for c3, got %+v", plan.Calls[2])
	}
}

func TestClassifyAppError(t *testing.T) {
	cases := []struct {
		name           string
		err            error
		wantClass      string
		wantRetryable  bool
		wantCodePrefix string
	}{
		{
			name:          "400 bad request",
			err:           kernel.BadRequest("bad param"),
			wantClass:     agentdto.ErrorClassInvalidArguments,
			wantRetryable: false,
		},
		{
			name:          "403 forbidden",
			err:           kernel.Forbidden("no permission"),
			wantClass:     agentdto.ErrorClassPermissionViolation,
			wantRetryable: false,
		},
		{
			name:          "404 not found",
			err:           kernel.NotFound("missing"),
			wantClass:     agentdto.ErrorClassStateConflict,
			wantRetryable: false,
		},
		{
			name:          "409 conflict",
			err:           kernel.Conflict("revision changed"),
			wantClass:     agentdto.ErrorClassStateConflict,
			wantRetryable: true,
		},
		{
			name:          "429 rate limited",
			err:           &kernel.AppError{Status: http.StatusTooManyRequests, Reason: "rate_limited", Message: "too many requests"},
			wantClass:     agentdto.ErrorClassAdmissionFailure,
			wantRetryable: true,
		},
		{
			name:          "502 upstream failure",
			err:           &kernel.AppError{Status: http.StatusBadGateway, Reason: "upstream_error", Message: "bad gateway", Retryable: true},
			wantClass:     agentdto.ErrorClassUpstreamFailure,
			wantRetryable: true,
		},
		{
			name:          "deadline exceeded",
			err:           context.DeadlineExceeded,
			wantClass:     agentdto.ErrorClassTimeout,
			wantRetryable: true,
		},
		{
			name:          "plain error not internal",
			err:           errors.New("boom"),
			wantClass:     agentdto.ErrorClassUpstreamFailure,
			wantRetryable: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := ClassifyAppError("fallback_code", tc.err)
			if res["errorClass"] != tc.wantClass {
				t.Fatalf("errorClass = %v, want %v (full=%+v)", res["errorClass"], tc.wantClass, res)
			}
			if res["errorClass"] == agentdto.ErrorClassInternal {
				t.Fatalf("ClassifyAppError must never flatten error into internal: %+v", res)
			}
			if res["retryable"] != tc.wantRetryable {
				t.Fatalf("retryable = %v, want %v", res["retryable"], tc.wantRetryable)
			}
		})
	}
}
