package repository

import (
	"context"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

func newRun(id string) *agentdto.AgentRun {
	now := time.Now().UTC()
	return &agentdto.AgentRun{
		ID: id, UserID: "u1", ProjectID: "p1", ConversationID: "c1", Status: agentdto.RunStatusQueued,
		IdempotencyKey: "idem-" + id, RequestHash: "hash", Revision: 1, CreatedAt: now, UpdatedAt: now, StateJSON: "{}",
	}
}

func TestLeaseFenceAndTakeover(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := New(db)
	ctx := context.Background()
	run := newRun("run-lease")
	if err := store.CreateRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	claimed, ok, err := store.ClaimRunLease(ctx, run.ID, "owner-a", now, 30*time.Second, agentdto.RunStatusRunning)
	if err != nil || !ok || claimed.LeaseEpoch != 1 || claimed.LeaseOwner != "owner-a" || claimed.Status != agentdto.RunStatusRunning {
		t.Fatalf("claim a failed: ok=%v err=%v claimed=%+v", ok, err, claimed)
	}
	// 有效租约不被其他实例抢占。
	if second, okSecond, errSecond := store.ClaimRunLease(ctx, run.ID, "owner-b", now.Add(5*time.Second), 30*time.Second, agentdto.RunStatusRunning); errSecond != nil || okSecond || second != nil {
		t.Fatalf("valid lease must not be taken over: ok=%v err=%v claimed=%+v", okSecond, errSecond, second)
	}
	if renewed, err := store.RenewRunLease(ctx, run.ID, "owner-a", 1, now.Add(60*time.Second), now.Add(10*time.Second)); err != nil || !renewed {
		t.Fatalf("renew failed: %v %v", renewed, err)
	}
	if renewed, _ := store.RenewRunLease(ctx, run.ID, "owner-a", 2, now.Add(60*time.Second), now); renewed {
		t.Fatal("stale epoch renewal must fail")
	}
	// 过期后 owner-b 以新 epoch 接管，旧实例写入被拒。
	claimedB, okB, errB := store.ClaimRunLease(ctx, run.ID, "owner-b", now.Add(90*time.Second), 30*time.Second, agentdto.RunStatusRunning)
	if errB != nil || !okB || claimedB.LeaseEpoch != 2 || claimedB.LeaseOwner != "owner-b" {
		t.Fatalf("takeover failed: ok=%v err=%v claimed=%+v", okB, errB, claimedB)
	}
	if updated, err := store.UpdateRunFenced(ctx, run.ID, claimedB.Revision, "owner-a", 1, map[string]any{"revision": claimedB.Revision + 1, "updated_at": now}); err != nil || updated {
		t.Fatalf("stale owner write must be rejected: updated=%v err=%v", updated, err)
	}
	if updated, err := store.UpdateRunFenced(ctx, run.ID, claimedB.Revision, "owner-b", 2, map[string]any{"revision": claimedB.Revision + 1, "updated_at": now}); err != nil || !updated {
		t.Fatalf("current owner write should succeed: updated=%v err=%v", updated, err)
	}
	if err := store.ReleaseRunLease(ctx, run.ID, "owner-b", 2); err != nil {
		t.Fatal(err)
	}
	reloaded, found, err := store.GetRun(ctx, run.ID)
	if err != nil || !found || reloaded.LeaseOwner != "" || reloaded.LeaseExpiresAt != nil || reloaded.Status != agentdto.RunStatusRunning {
		t.Fatalf("release lease should keep status and clear owner: %+v err=%v", reloaded, err)
	}
}

func TestDeleteConversationDataScopedToUserAndConversation(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := New(db)
	ctx := context.Background()
	seed := func(id, userID, conversationID string) {
		now := time.Now().UTC()
		run := newRun(id)
		run.UserID = userID
		run.ConversationID = conversationID
		if err := store.CreateRun(ctx, run); err != nil {
			t.Fatal(err)
		}
		if err := store.AppendEvent(ctx, &agentdto.AgentRunEvent{RunID: id, Sequence: 1, Kind: "run_status", PayloadJSON: "{}", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := store.CreatePiSession(ctx, &agentmodel.AgentPiSession{ID: "ps-" + id, ConversationID: conversationID, RunID: id, Revision: 1, SessionJSONL: "{}", CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.CreateToolCall(ctx, &agentdto.AgentToolCall{ID: "tc-" + id, RunID: id, CallID: "call-1", ToolName: "get_node", Status: "completed", CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	seed("run-a", "u1", "c1")
	seed("run-b", "u1", "c2")
	seed("run-c", "u2", "c1")

	deleted, err := store.DeleteConversationData(ctx, "u1", "", "c1")
	if err != nil || deleted != 1 {
		t.Fatalf("delete u1/c1 failed: deleted=%d err=%v", deleted, err)
	}
	if _, found, _ := store.GetRun(ctx, "run-a"); found {
		t.Fatal("run-a should be deleted")
	}
	if events, _ := store.ListEventsAfter(ctx, "run-a", 0, 10); len(events) != 0 {
		t.Fatalf("run-a events should be deleted: %d", len(events))
	}
	if _, found, _ := store.LatestPiSessionByRun(ctx, "run-a"); found {
		t.Fatal("run-a pi session should be deleted")
	}
	if _, found, _ := store.GetToolCall(ctx, "run-a", "call-1"); found {
		t.Fatal("run-a tool call should be deleted")
	}
	for _, kept := range []string{"run-b", "run-c"} {
		if _, found, _ := store.GetRun(ctx, kept); !found {
			t.Fatalf("%s should be kept", kept)
		}
		if events, _ := store.ListEventsAfter(ctx, kept, 0, 10); len(events) == 0 {
			t.Fatalf("%s events should be kept", kept)
		}
		if _, found, _ := store.LatestPiSessionByRun(ctx, kept); !found {
			t.Fatalf("%s pi session should be kept", kept)
		}
		if _, found, _ := store.GetToolCall(ctx, kept, "call-1"); !found {
			t.Fatalf("%s tool call should be kept", kept)
		}
	}
	if again, err := store.DeleteConversationData(ctx, "u1", "", "c1"); err != nil || again != 0 {
		t.Fatalf("repeat delete must be idempotent: deleted=%d err=%v", again, err)
	}
	if _, err := store.DeleteConversationData(ctx, "", "", "c1"); err == nil {
		t.Fatal("empty userID must be rejected")
	}
}

func TestEventsPiSessionsToolCallIdempotencyAndCleanup(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := New(db)
	ctx := context.Background()
	run := newRun("run-data")
	if err := store.CreateRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	seq, err := store.NextEventSequence(ctx, run.ID)
	if err != nil || seq != 1 {
		t.Fatalf("first seq should be 1: %d %v", seq, err)
	}
	if err := store.AppendEvent(ctx, &agentdto.AgentRunEvent{RunID: run.ID, Sequence: 1, Kind: "run_status", PayloadJSON: "{}", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendEvent(ctx, &agentdto.AgentRunEvent{RunID: run.ID, Sequence: 2, Kind: "run_status", PayloadJSON: "{}", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	events, err := store.ListEventsAfter(ctx, run.ID, 0, 10)
	if err != nil || len(events) != 2 || events[1].Sequence != 2 {
		t.Fatalf("events listing failed: %+v err=%v", events, err)
	}
	if seq, _ := store.NextEventSequence(ctx, run.ID); seq != 3 {
		t.Fatalf("next seq should be 3, got %d", seq)
	}

	now := time.Now().UTC()
	if err := store.CreatePiSession(ctx, &agentmodel.AgentPiSession{ID: "ps1", ConversationID: "c1", RunID: run.ID, Revision: 1, SessionJSONL: "v1", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreatePiSession(ctx, &agentmodel.AgentPiSession{ID: "ps2", ConversationID: "c1", RunID: run.ID, Revision: 2, SessionJSONL: "v2", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for _, scope := range [][2]string{{"other", run.ProjectID}, {run.UserID, "other"}} {
		if _, ok, err := store.LatestPiSessionByConversation(ctx, scope[0], scope[1], "c1"); err != nil || ok {
			t.Fatalf("跨范围读取: %v %v", ok, err)
		}
	}
	latest, found, err := store.LatestPiSessionByConversation(ctx, run.UserID, run.ProjectID, "c1")
	if err != nil || !found || latest.SessionJSONL != "v2" || latest.Revision != 2 {
		t.Fatalf("latest session wrong: %+v err=%v", latest, err)
	}

	call := &agentdto.AgentToolCall{ID: "tc1", RunID: run.ID, CallID: "call-1", ToolName: "get_node", Status: "running", CreatedAt: now, UpdatedAt: now}
	created, err := store.CreateToolCall(ctx, call)
	if err != nil || !created {
		t.Fatalf("create tool call failed: %v %v", created, err)
	}
	duplicate, err := store.CreateToolCall(ctx, &agentdto.AgentToolCall{ID: "tc2", RunID: run.ID, CallID: "call-1", ToolName: "get_node", Status: "running", CreatedAt: now, UpdatedAt: now})
	if err != nil || duplicate {
		t.Fatalf("duplicate call should be rejected: %v %v", duplicate, err)
	}
	if err := store.UpdateToolCallResult(ctx, run.ID, "call-1", "completed", `{"ok":true}`, 1); err == nil {
		t.Fatal("wrong lease accepted")
	}
	if err := store.UpdateToolCallResult(ctx, run.ID, "call-1", "completed", `{"ok":true}`, call.LeaseEpoch); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateToolCallResult(ctx, run.ID, "call-1", "completed", `{"ok":false}`, call.LeaseEpoch); err == nil {
		t.Fatal("completed result overwritten")
	}
	stored, found, err := store.GetToolCall(ctx, run.ID, "call-1")
	if err != nil || !found || stored.Status != "completed" || stored.ResultJSON != `{"ok":true}` {
		t.Fatalf("tool call replay data wrong: %+v err=%v", stored, err)
	}

	// 归档清理保留 run 行但清除事件/会话/工具调用与 state_json。
	if err := store.DeleteRunArtifacts(ctx, []string{run.ID}); err != nil {
		t.Fatal(err)
	}
	if err := store.ClearRunState(ctx, []string{run.ID}); err != nil {
		t.Fatal(err)
	}
	events, _ = store.ListEventsAfter(ctx, run.ID, 0, 10)
	if len(events) != 0 {
		t.Fatalf("events should be cleaned, got %d", len(events))
	}
	if _, found, _ := store.GetToolCall(ctx, run.ID, "call-1"); found {
		t.Fatal("tool call should be cleaned")
	}
	if _, found, _ := store.LatestPiSessionByConversation(ctx, run.UserID, run.ProjectID, "c1"); found {
		t.Fatal("pi session should be cleaned")
	}
	reloaded, found, _ := store.GetRun(ctx, run.ID)
	if !found || reloaded.StateJSON != "" {
		t.Fatalf("run row should be kept with empty state: %+v found=%v", reloaded, found)
	}
}

func TestContextUsagesUpToReadsLatestPerScopeIncludingInvalidated(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := New(db)
	ctx := context.Background()
	run := newRun("run-usage")
	if err := store.CreateRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	appendUsage := func(sequence int64, payload string) {
		if err := store.AppendEvent(ctx, &agentdto.AgentRunEvent{RunID: run.ID, Sequence: sequence, Kind: agentdto.EventContextUsage, PayloadJSON: payload, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	appendUsage(1, `{"schemaVersion":1,"scope":"model_input","state":"available","source":"gateway_estimate","step":1,"attempt":1,"tokens":100}`)
	appendUsage(2, `{"schemaVersion":1,"scope":"model_input","state":"invalidated","step":1,"attempt":1,"reason":"retry"}`)
	appendUsage(3, `{"schemaVersion":1,"scope":"session","state":"available","source":"pi_estimate","tokens":200}`)
	appendUsage(4, `{"schemaVersion":1,"scope":"model_input","state":"available","source":"gateway_estimate","step":2,"attempt":1,"tokens":300}`)
	latest, err := store.ContextUsagesUpTo(ctx, run.ID, 3)
	if err != nil || len(latest) != 2 {
		t.Fatalf("读取水位内最新记录失败: %+v err=%v", latest, err)
	}
	for _, record := range latest {
		if record.Sequence > 3 {
			t.Fatalf("不得读取水位之后记录: %+v", record)
		}
		if record.Payload.Scope == agentdto.ContextUsageScopeModelInput {
			if record.Sequence != 2 || record.Payload.State != agentdto.ContextUsageStateInvalidated || record.Payload.Reason != "retry" {
				t.Fatalf("必须保留最新失效记录而不回退: %+v", record)
			}
		}
	}
	// 最新记录损坏时不回退到更老的有效值；另一个范围仍可独立读取。
	appendUsage(5, `{"scope":"model_input","schemaVersion":1}`)
	afterCorrupt, err := store.ContextUsagesUpTo(ctx, run.ID, 5)
	if err != nil {
		t.Fatal(err)
	}
	seenModel := false
	for _, record := range afterCorrupt {
		if record.Payload.Scope == agentdto.ContextUsageScopeModelInput {
			seenModel = true
		}
		if record.Payload.Scope == agentdto.ContextUsageScopeSession && *record.Payload.Tokens != 200 {
			t.Fatalf("会话范围读取错误: %+v", record)
		}
	}
	if seenModel {
		t.Fatalf("损坏最新记录不得回退到旧值: %+v", afterCorrupt)
	}
}
