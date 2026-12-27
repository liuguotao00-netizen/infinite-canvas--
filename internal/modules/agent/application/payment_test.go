package application

import (
	"encoding/json"
	"mfncanvas/internal/modules/agent/dto"
	"testing"
)

func approveStage(t *testing.T, s *Service, stage string) map[string]any {
	t.Helper()
	ctx := t.Context()
	rows, e := s.ListActions(ctx, "u1", "p1", "c1")
	if e != nil {
		t.Fatal(e)
	}
	for _, c := range rows {
		if c.Intent.Stage != stage || c.Approval.State != "pending" {
			continue
		}
		d := dto.ActionDecision{ProjectID: "p1", ConversationID: "c1", ApprovalID: c.Approval.ID, Version: c.Intent.Version, Digest: c.Intent.Digest, Key: c.Approval.ID, Decision: "approved"}
		for range 2 {
			out, err := s.DecideAction(ctx, "u1", d)
			if err != nil || out.Attempt.State != "completed" {
				t.Fatalf("批准%s失败: %+v %v", stage, out, err)
			}
		}
		call, ok, err := s.store.GetToolCall(ctx, c.Intent.RunID, c.Intent.CallID)
		if !ok || err != nil {
			t.Fatal(err)
		}
		var result map[string]any
		if e := json.Unmarshal([]byte(call.ResultJSON), &result); e != nil {
			t.Fatal(e)
		}
		return result
	}
	t.Fatalf("未找到待审批 %s: %+v", stage, rows)
	return nil
}
