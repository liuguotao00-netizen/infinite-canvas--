package application

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/runtime"
	"mfncanvas/internal/platform/kernel"
)

func insertConversationRunWithArtifacts(t *testing.T, svc *Service, run *agentdto.AgentRun) {
	t.Helper()
	ctx := context.Background()
	if err := svc.store.CreateRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.AppendEvent(ctx, &agentdto.AgentRunEvent{RunID: run.ID, Sequence: 1, Kind: "run_status", PayloadJSON: "{}", CreatedAt: run.CreatedAt}); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.CreatePiSession(ctx, &agentmodel.AgentPiSession{
		ID: "ps-" + run.ID, ConversationID: run.ConversationID, RunID: run.ID, Revision: 1, SessionJSONL: "{}", CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.store.CreateToolCall(ctx, &agentdto.AgentToolCall{
		ID: "tc-" + run.ID, RunID: run.ID, CallID: "call-1", ToolName: "get_canvas_summary", Status: "completed", ResultJSON: "{}", CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt,
	}); err != nil {
		t.Fatal(err)
	}
}

func newConversationRun(id, userID, projectID, conversationID string) *agentdto.AgentRun {
	now := time.Now().UTC()
	return &agentdto.AgentRun{
		ID: id, UserID: userID, ProjectID: projectID, ConversationID: conversationID,
		Status: agentdto.RunStatusCompleted, IdempotencyKey: "idem-" + id, RequestHash: "hash",
		Revision: 1, StateJSON: "{}", CreatedAt: now, UpdatedAt: now,
	}
}

func assertRunDataRemoved(t *testing.T, svc *Service, runID string) {
	t.Helper()
	ctx := context.Background()
	if _, found, err := svc.store.GetRun(ctx, runID); err != nil || found {
		t.Fatalf("run %s should be removed: found=%v err=%v", runID, found, err)
	}
	if events := eventsForRun(t, svc, runID); len(events) != 0 {
		t.Fatalf("events of %s should be removed, got %d", runID, len(events))
	}
	if _, found, err := svc.store.LatestPiSessionByRun(ctx, runID); err != nil || found {
		t.Fatalf("pi session of %s should be removed: found=%v err=%v", runID, found, err)
	}
	if _, found, err := svc.store.GetToolCall(ctx, runID, "call-1"); err != nil || found {
		t.Fatalf("tool call of %s should be removed: found=%v err=%v", runID, found, err)
	}
}

func assertRunDataKept(t *testing.T, svc *Service, runID string) {
	t.Helper()
	ctx := context.Background()
	if _, found, err := svc.store.GetRun(ctx, runID); err != nil || !found {
		t.Fatalf("run %s should be kept: found=%v err=%v", runID, found, err)
	}
	if events := eventsForRun(t, svc, runID); len(events) == 0 {
		t.Fatalf("events of %s should be kept", runID)
	}
	if _, found, err := svc.store.LatestPiSessionByRun(ctx, runID); err != nil || !found {
		t.Fatalf("pi session of %s should be kept: found=%v err=%v", runID, found, err)
	}
	if _, found, err := svc.store.GetToolCall(ctx, runID, "call-1"); err != nil || !found {
		t.Fatalf("tool call of %s should be kept: found=%v err=%v", runID, found, err)
	}
}

func assertRunKept(t *testing.T, svc *Service, runID string) {
	t.Helper()
	ctx := context.Background()
	run, found, err := svc.store.GetRun(ctx, runID)
	if err != nil || !found {
		t.Fatalf("run %s should be kept: found=%v err=%v", runID, found, err)
	}
	if agentserviceIsTerminal(run) {
		t.Fatalf("run %s should not be cancelled by unrelated cleanup: %+v", runID, run)
	}
}

func agentserviceIsTerminal(run *agentdto.AgentRun) bool {
	return run.Status != agentdto.RunStatusQueued && run.Status != agentdto.RunStatusRunning
}

func TestDeleteConversationScopesByUserAndConversationAndIsIdempotent(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()

	insertConversationRunWithArtifacts(t, svc, newConversationRun("run-u1-cdel-a", "u1", "p1", "c-del"))
	insertConversationRunWithArtifacts(t, svc, newConversationRun("run-u1-cdel-b", "u1", "p1", "c-del"))
	insertConversationRunWithArtifacts(t, svc, newConversationRun("run-u1-ckeep", "u1", "p1", "c-keep"))
	insertConversationRunWithArtifacts(t, svc, newConversationRun("run-u1-other-project", "u1", "p2", "c-keep-2"))
	// 同一 conversationId 下其他用户的数据必须完全隔离。
	insertConversationRunWithArtifacts(t, svc, newConversationRun("run-u2-cdel", "u2", "p1", "c-del"))

	// u2 删除同名会话只影响 u2 自己的数据。
	deleted, err := svc.DeleteConversation(ctx, "u2", "p1", "c-del")
	if err != nil || deleted != 1 {
		t.Fatalf("u2 delete should remove only own run: deleted=%d err=%v", deleted, err)
	}
	assertRunDataRemoved(t, svc, "run-u2-cdel")
	assertRunDataKept(t, svc, "run-u1-cdel-a")
	assertRunDataKept(t, svc, "run-u1-other-project")

	// u1 删除 c-del：仅清理 u1 在该会话下的两条 Run，不影响同用户其他会话/画布。
	deleted, err = svc.DeleteConversation(ctx, "u1", "p1", "c-del")
	if err != nil || deleted != 2 {
		t.Fatalf("u1 delete should remove 2 runs: deleted=%d err=%v", deleted, err)
	}
	assertRunDataRemoved(t, svc, "run-u1-cdel-a")
	assertRunDataRemoved(t, svc, "run-u1-cdel-b")
	assertRunDataKept(t, svc, "run-u1-ckeep")
	assertRunDataKept(t, svc, "run-u1-other-project")

	// 幂等：重复删除不报错、不删除其他数据。
	deleted, err = svc.DeleteConversation(ctx, "u1", "p1", "c-del")
	if err != nil || deleted != 0 {
		t.Fatalf("repeat delete should be idempotent: deleted=%d err=%v", deleted, err)
	}
	assertRunDataKept(t, svc, "run-u1-ckeep")
	assertRunDataKept(t, svc, "run-u1-other-project")
}

func TestDeleteConversationCancelsActiveRunKillsNodeAndBlocksLateWrite(t *testing.T) {
	ports, _, _, _, media, _ := newTestPorts()
	bridgePort := &testBridgePort{}
	script := writeFakeNodeScript(t, `
process.stdout.write(JSON.stringify({ type: "ready" }) + "\n");
setTimeout(() => process.exit(0), 60000);
`)
	manager := runtime.NewManager(runtime.Config{
		NodeBinary: "node", RuntimeScript: script, MaxProcesses: 1, QueueTimeout: time.Second,
		NodeMemoryMB: 128, RunTempRoot: t.TempDir(),
	})
	ports.Bridge = bridgePort
	ports.Processes = manager
	_, svc := newTestService(t, ports)
	ctx := context.Background()

	created, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ConversationID: "c-active", ProjectID: "p1", Prompt: "长任务", IdempotencyKey: "idem-delete-active",
		ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	runID := created.Run.ID
	waitFor(t, 5*time.Second, func() bool {
		proc, exists := manager.ActiveProcess(runID)
		return exists && proc != nil
	}, "fake node should be running")
	// 模拟运行中已有一个活跃媒体任务，验证删除前会按取消规则取消它。
	if err := svc.store.DB().WithContext(ctx).Model(&agentmodel.AgentRun{}).Where("id = ?", runID).Update("active_task_id", "task-active-del").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.store.CreateToolCall(ctx, &agentdto.AgentToolCall{
		ID: "tc-active", RunID: runID, CallID: "before-delete", ToolName: "get_canvas_summary", Status: "completed", ResultJSON: "{}",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.CreatePiSession(ctx, &agentmodel.AgentPiSession{
		ID: "ps-active", ConversationID: "c-active", RunID: runID, Revision: 1, SessionJSONL: "{}",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	deleted, err := svc.DeleteConversation(ctx, "u1", "p1", "c-active")
	if err != nil || deleted != 1 {
		t.Fatalf("delete active conversation failed: deleted=%d err=%v", deleted, err)
	}
	if manager.ActiveCount() != 0 {
		t.Fatalf("node process should be terminated before deletion, active=%d", manager.ActiveCount())
	}
	if len(media.canceled) != 1 || media.canceled[0] != "task-active-del" {
		t.Fatalf("active media task should be cancelled before deletion: %+v", media.canceled)
	}
	assertRunDataRemoved(t, svc, runID)
	if _, found, err := svc.store.GetToolCall(ctx, runID, "before-delete"); err != nil || found {
		t.Fatalf("pre-delete tool call should be removed: found=%v err=%v", found, err)
	}

	// 删除后旧运行时迟到的工具调用必须被拒绝，且不能复活已删除的数据。
	lateResp, err := svc.HandleTool(ctx, testFence(runID), agentdto.BridgeToolRequest{ProtocolVersion: agentdto.BridgeProtocolVersion, RunID: runID, CallID: "late-call", Name: "get_canvas_summary"})
	if err != nil {
		t.Fatalf("late tool call should be rejected without internal error: %v", err)
	}
	if code, _ := lateResp.Details["code"].(string); code != "run_closed" {
		t.Fatalf("late tool call should return run_closed, got %+v", lateResp.Details)
	}
	if _, found, err := svc.store.GetToolCall(ctx, runID, "late-call"); err != nil || found {
		t.Fatalf("late tool call must not resurrect tool_calls: found=%v err=%v", found, err)
	}
	if _, found, err := svc.store.GetRun(ctx, runID); err != nil || found {
		t.Fatalf("late write must not resurrect run: found=%v err=%v", found, err)
	}
}

func TestDeleteConversationDataCascadeCancelsActiveScope(t *testing.T) {
	ports, _, _, _, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.ID = "run-cascade"
		run.IdempotencyKey = "idem-cascade"
		run.ProjectID = "p-cascade"
		run.ConversationID = "c-cascade"
		run.ActiveTaskID = "task-cascade"
	})
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.ID = "run-cascade-other"
		run.IdempotencyKey = "idem-cascade-other"
		run.ProjectID = "p-other"
		run.ConversationID = "c-other"
	})
	if err := svc.DeleteConversationData(ctx, "u1", "p-cascade", ""); err != nil {
		t.Fatal(err)
	}
	if len(media.canceled) != 1 || media.canceled[0] != "task-cascade" {
		t.Fatalf("cascade delete should cancel active task: %+v", media.canceled)
	}
	assertRunDataRemoved(t, svc, "run-cascade")
	assertRunKept(t, svc, "run-cascade-other")
}

func seedConversationMetadata(t *testing.T, svc *Service, userID, projectID, conversationID string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	if _, err := svc.store.SaveWork(ctx, userID, projectID, conversationID, agentdto.WorkSnapshot{Version: 1, Since: now}); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.SaveProjectCheckpoint(ctx, userID, projectID, conversationID, `{"version":1}`, "hash", now); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.store.SetPermission(ctx, agentdto.SessionPermission{UserID: userID, ProjectID: projectID, ConversationID: conversationID, Mode: "auto", Version: 0, MaxCreditsMicrocredits: 200_000_000}); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.CreateWaitingCall(ctx, &agentmodel.WaitingCall{
		ID: "wait-" + conversationID, UserID: userID, ProjectID: projectID, ConversationID: conversationID,
		Runtime: "external", RunID: "platform-" + conversationID, CallID: "call-" + conversationID, ToolName: "present_choices",
		FormID: "form-" + conversationID, FormVersion: 1, Status: agentdto.WaitingCallStatusWaiting,
		ArgumentsJSON: `{"fields":[]}`, ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
}

func seedActionCard(t *testing.T, svc *Service, intentID, userID, projectID, conversationID, stage, attemptState, approvalState string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	runID := "run-" + intentID
	if _, found, err := svc.store.GetRun(ctx, runID); err != nil {
		t.Fatal(err)
	} else if !found {
		insertConversationRunWithArtifacts(t, svc, newConversationRun(runID, userID, projectID, conversationID))
	}
	if err := svc.store.DB().WithContext(ctx).Create(&agentmodel.ActionIntent{
		ID: intentID, ActionKey: "key-" + intentID, UserID: userID, ProjectID: projectID, ConversationID: conversationID,
		Runtime: "api", RunID: runID, CallID: "call-" + intentID, Tool: "generate_image", Stage: stage,
		Version: 1, Revision: 1, PolicyRevision: 1, Command: `{"request":{"nodeId":"n1"}}`, Digest: "digest-" + intentID, CreatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.store.DB().WithContext(ctx).Create(&agentmodel.Approval{
		ID: "approval-" + intentID, IntentID: intentID, State: approvalState, ExpiresAt: now.Add(time.Hour), Source: "manual",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.store.DB().WithContext(ctx).Create(&agentmodel.ExecutionAttempt{
		ID: "attempt-" + intentID, IntentID: intentID, State: attemptState, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestDeleteConversationCleansAllScopedDataAndKeepsLongTermMemory(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	now := time.Now().UTC()

	insertConversationRunWithArtifacts(t, svc, newConversationRun("run-clean", "u1", "p1", "c-clean"))
	if err := svc.store.CreateRunContext(ctx, &agentmodel.AgentRunContext{RunID: "run-clean", MemoryMode: "auto", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	seedConversationMetadata(t, svc, "u1", "p1", "c-clean")
	seedActionCard(t, svc, "intent-clean", "u1", "p1", "c-clean", "canvas", "completed", "approved")

	// 同账号不同画布/会话、同会话不同账号，以及长期记忆/Profile 均不得随会话删除。
	insertConversationRunWithArtifacts(t, svc, newConversationRun("run-other-conv", "u1", "p1", "c-keep"))
	insertConversationRunWithArtifacts(t, svc, newConversationRun("run-other-project", "u1", "p2", "c-clean"))
	insertConversationRunWithArtifacts(t, svc, newConversationRun("run-other-user", "u2", "p1", "c-clean"))
	seedConversationMetadata(t, svc, "u1", "p1", "c-keep")
	if err := svc.store.DB().WithContext(ctx).Create(&agentmodel.AgentMemoryDocument{UserID: "u1", EntriesJSON: "[]", Revision: 2, Mode: "auto", Capacity: 5000, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.store.DB().WithContext(ctx).Create(&agentmodel.AgentMemoryRevision{ID: "rev-mem", UserID: "u1", Actor: "user", Status: agentdto.AgentMemoryRevisionApplied, CreatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.store.DB().WithContext(ctx).Create(&agentmodel.AgentProfile{ID: "profile-u1", UserID: "u1", Scope: "user", Content: "偏好", Revision: 1, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}

	deleted, err := svc.DeleteConversation(ctx, "u1", "p1", "c-clean")
	if err != nil || deleted != 2 {
		t.Fatalf("delete should remove only scoped runs: deleted=%d err=%v", deleted, err)
	}
	assertRunDataRemoved(t, svc, "run-clean")
	assertRunDataRemoved(t, svc, "run-intent-clean")
	var count int64
	for name, model := range map[string]any{"intent": &agentmodel.ActionIntent{}, "approval": &agentmodel.Approval{}, "attempt": &agentmodel.ExecutionAttempt{}, "waiting": &agentmodel.WaitingCall{}, "work": &agentmodel.ConversationWork{}, "checkpoint": &agentmodel.ProjectCheckpoint{}, "permission": &agentmodel.SessionPermission{}, "run_context": &agentmodel.AgentRunContext{}} {
		count = 0
		query := svc.store.DB().WithContext(ctx).Model(model)
		switch name {
		case "intent", "waiting", "work", "checkpoint", "permission":
			query = query.Where("project_id = ? AND conversation_id = ?", "p1", "c-clean")
		}
		if err := query.Count(&count).Error; err != nil {
			t.Fatalf("count %s: %v", name, err)
		}
		if count != 0 {
			t.Fatalf("%s of cleaned conversation should be removed, remaining=%d", name, count)
		}
	}
	for _, runID := range []string{"run-other-conv", "run-other-project", "run-other-user"} {
		assertRunDataKept(t, svc, runID)
	}
	var memoryCount, revisionCount, profileCount int64
	svc.store.DB().WithContext(ctx).Model(&agentmodel.AgentMemoryDocument{}).Where("user_id = ?", "u1").Count(&memoryCount)
	svc.store.DB().WithContext(ctx).Model(&agentmodel.AgentMemoryRevision{}).Where("user_id = ?", "u1").Count(&revisionCount)
	svc.store.DB().WithContext(ctx).Model(&agentmodel.AgentProfile{}).Where("user_id = ?", "u1").Count(&profileCount)
	if memoryCount != 1 || revisionCount != 1 || profileCount != 1 {
		t.Fatalf("long-term memory/profile must be kept: memory=%d revisions=%d profiles=%d", memoryCount, revisionCount, profileCount)
	}
	if work, found, err := svc.store.GetProjectCheckpoint(ctx, "u1", "p1", "c-keep"); err != nil || !found || work == nil {
		t.Fatalf("other conversation metadata should be kept: found=%v err=%v", found, err)
	}
}

func TestDeleteConversationBlockedByUnresolvedPayment(t *testing.T) {
	for _, attemptState := range []string{"ready", "claimed", "unconfirmed"} {
		t.Run(attemptState, func(t *testing.T) {
			ports, _, _, _, media, _ := newTestPorts()
			_, svc := newTestService(t, ports)
			svc.closed.Store(true)
			ctx := context.Background()
			insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
				run.ID = "run-paid-" + attemptState
				run.IdempotencyKey = "idem-paid-" + attemptState
				run.ProjectID = "p1"
				run.ConversationID = "c-paid"
				run.Status = agentdto.RunStatusCompleted
			})
			seedActionCard(t, svc, "intent-paid-"+attemptState, "u1", "p1", "c-paid", "media", attemptState, "approved")
			// 未决收费尝试必须阻止清理，且不得落墓碑、不得取消仍在运行的 Run 或删除审批依据。
			active, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
				ConversationID: "c-paid", ProjectID: "p1", Prompt: "仍在运行", IdempotencyKey: "idem-active-" + attemptState,
				ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200,
			})
			if err != nil {
				t.Fatal(err)
			}
			deleted, err := svc.DeleteConversation(ctx, "u1", "p1", "c-paid")
			if deleted != 0 || err == nil {
				t.Fatalf("unresolved paid attempt must block deletion: deleted=%d err=%v", deleted, err)
			}
			appErr, ok := err.(*kernel.AppError)
			if !ok || appErr.Reason != kernel.ReasonAgentPaymentUnresolved || appErr.Status != 409 {
				t.Fatalf("expected 409 agent_payment_unresolved, got %#v", err)
			}
			if hasTombstone, tombErr := svc.store.IsConversationDeleted(ctx, "u1", "p1", "c-paid"); tombErr != nil || hasTombstone {
				t.Fatalf("blocked delete must not leave tombstone: has=%v err=%v", hasTombstone, tombErr)
			}
			if len(media.canceled) != 0 {
				t.Fatalf("unresolved paid attempt must not cancel active run task before evidence is resolved: %+v", media.canceled)
			}
			stillActive, found, getErr := svc.store.GetRun(ctx, active.Run.ID)
			if getErr != nil || !found || stillActive.Status == agentdto.RunStatusCancelled {
				t.Fatalf("active run must remain untouched: found=%v err=%v run=%+v", found, getErr, stillActive)
			}
			// 审批、意图与尝试均保留。
			cards, cardErr := svc.store.ActionCards(ctx, "u1", "p1", "c-paid", "approval-intent-paid-"+attemptState)
			if cardErr != nil || len(cards) != 1 || cards[0].Attempt.State != attemptState {
				t.Fatalf("paid evidence must be kept: cards=%+v err=%v", cards, cardErr)
			}
			// 尝试收敛后重试：取消活跃 Run、清理会话数据并永久落 deleted 墓碑防复用。
			if err := svc.store.DB().WithContext(ctx).Model(&agentmodel.ExecutionAttempt{}).
				Where("id = ?", "attempt-intent-paid-"+attemptState).Update("state", "failed").Error; err != nil {
				t.Fatal(err)
			}
			deleted, err = svc.DeleteConversation(ctx, "u1", "p1", "c-paid")
			if err != nil || deleted != 3 {
				t.Fatalf("converged retry should clean conversation: deleted=%d err=%v", deleted, err)
			}
			assertRunDataRemoved(t, svc, "run-paid-"+attemptState)
			assertRunDataRemoved(t, svc, "run-intent-paid-"+attemptState)
			assertRunDataRemoved(t, svc, active.Run.ID)
			if hasTombstone, tombErr := svc.store.IsConversationDeleted(ctx, "u1", "p1", "c-paid"); tombErr != nil || !hasTombstone {
				t.Fatalf("deleted tombstone must remain permanently: has=%v err=%v", hasTombstone, tombErr)
			}
		})
	}
}

// TestDeletedConversationIDCannotBeReused 验证 W4-02 硬切契约：
// 已进入 deleting 或 deleted 墓碑的 conversation_id 永久禁止复用，
// CreateRun / SessionAccess(SetPermission) / SaveProjectCheckpoint / SaveWork 均直接返回冲突拒绝且绝不清库。
func TestDeletedConversationIDCannotBeReused(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	svc.closed.Store(true)
	ctx := context.Background()

	seedConversationMetadata(t, svc, "u1", "p1", "c-tomb")
	seedActionCard(t, svc, "intent-tomb-pending", "u1", "p1", "c-tomb", "media", "waiting", "pending")
	if _, err := svc.DeleteConversation(ctx, "u1", "p1", "c-tomb"); err != nil {
		t.Fatalf("delete conversation failed: %v", err)
	}

	// 1. CreateRun 必须直接返回 409 拒绝复用。
	_, createErr := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ConversationID: "c-tomb", ProjectID: "p1", Prompt: "尝试复用",
		IdempotencyKey: "idem-reuse-create", ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200,
	})
	var appErr *kernel.AppError
	if !errors.As(createErr, &appErr) || appErr.Status != 409 || !errors.Is(createErr, repository.ErrConversationDeleted) {
		t.Fatalf("CreateRun on deleted conversation must return 409 ErrConversationDeleted, got %v", createErr)
	}

	// 2. SessionAccess(save=true) / SetPermission 必须直接返回 409 拒绝复用。
	_, permErr := svc.SessionAccess(ctx, "u1", agentdto.SessionPermission{
		ProjectID: "p1", ConversationID: "c-tomb", Mode: "auto", Version: 0, MaxCreditsMicrocredits: 200_000_000,
	}, true)
	if !errors.As(permErr, &appErr) || appErr.Status != 409 || !errors.Is(permErr, repository.ErrConversationDeleted) {
		t.Fatalf("SessionAccess save on deleted conversation must return 409 ErrConversationDeleted, got %v", permErr)
	}

	// 3. SaveProjectCheckpoint 必须返回 ErrConversationDeleted 拒绝复用。
	if err := svc.store.SaveProjectCheckpoint(ctx, "u1", "p1", "c-tomb", `{"version":1}`, "h1", time.Now().UTC()); !errors.Is(err, repository.ErrConversationDeleted) {
		t.Fatalf("SaveProjectCheckpoint on deleted conversation must return ErrConversationDeleted, got %v", err)
	}

	// 4. SaveWork 必须返回 ErrConversationDeleted 拒绝复用。
	if _, err := svc.store.SaveWork(ctx, "u1", "p1", "c-tomb", agentdto.WorkSnapshot{Version: 1, Since: time.Now().UTC()}); !errors.Is(err, repository.ErrConversationDeleted) {
		t.Fatalf("SaveWork on deleted conversation must return ErrConversationDeleted, got %v", err)
	}

	// 5. 全新 UUID conversation_id 正常创建不受影响。
	fresh, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ConversationID: "c-brand-new", ProjectID: "p1", Prompt: "全新会话",
		IdempotencyKey: "idem-fresh-conv", ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200,
	})
	if err != nil || fresh.Run.ID == "" {
		t.Fatalf("brand new conversation id must succeed: run=%+v err=%v", fresh, err)
	}
	// CreateRun 与首条 run_status 事件在单事务原子写入。
	events := eventsForRun(t, svc, fresh.Run.ID)
	if len(events) != 1 || events[0].Kind != agentdto.EventRunStatus {
		t.Fatalf("CreateRun must atomically persist initial run_status event, got %+v", events)
	}
}

// TestSaveCheckpointNeverDeletesConversation 验证当会话处于 deleting 墓碑等待旧 Run 退出期间，
// 并发 SaveProjectCheckpoint / SetPermission / CreateRun 直接返回冲突拒绝，绝不触发清库、不删除未完成清理的会话数据或覆盖墓碑。
func TestSaveCheckpointNeverDeletesConversation(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	runner := newBlockingRuntimeRunner()
	ports.Processes = runner
	_, svc := newTestService(t, ports)
	svc.closed.Store(true)
	ctx := context.Background()

	const projectID = "p-race"
	const conversationID = "c-race"
	canvas.project.ID = projectID
	oldRun := insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.ID = "run-old-version"
		run.IdempotencyKey = "idem-old-version"
		run.ProjectID = projectID
		run.ConversationID = conversationID
	})
	seedConversationMetadata(t, svc, "u1", projectID, conversationID)
	session := runner.register(oldRun.ID)

	deleteResult := make(chan struct {
		deleted int64
		err     error
	}, 1)
	go func() {
		deleted, err := svc.DeleteConversation(ctx, "u1", projectID, conversationID)
		deleteResult <- struct {
			deleted int64
			err     error
		}{deleted: deleted, err: err}
	}()
	waitFor(t, 5*time.Second, func() bool {
		select {
		case <-session.waiting:
			return true
		default:
			return false
		}
	}, "删除应落 deleting 墓碑并进入等待旧 Run 进程退出窗口")

	// deleting 期间调用 SaveProjectCheckpoint / SetPermission / CreateRun 均直接拒绝，且不得触发清库！
	if err := svc.store.SaveProjectCheckpoint(ctx, "u1", projectID, conversationID, `{"version":2}`, "hash-2", time.Now().UTC()); !errors.Is(err, repository.ErrConversationDeleted) {
		t.Fatalf("SaveProjectCheckpoint during deleting must return ErrConversationDeleted, got %v", err)
	}
	if _, err := svc.store.SetPermission(ctx, agentdto.SessionPermission{UserID: "u1", ProjectID: projectID, ConversationID: conversationID, Mode: "read_only", Version: 1}); !errors.Is(err, repository.ErrConversationDeleted) {
		t.Fatalf("SetPermission during deleting must return ErrConversationDeleted, got %v", err)
	}
	if _, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ConversationID: conversationID, ProjectID: projectID, Prompt: "并发复用",
		IdempotencyKey: "idem-concurrent-reuse", ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200,
	}); !errors.Is(err, repository.ErrConversationDeleted) {
		t.Fatalf("CreateRun during deleting must return ErrConversationDeleted, got %v", err)
	}
	// 确认 SaveProjectCheckpoint 绝未触发清库：在旧进程尚未退出、Finalize 尚未执行前，旧数据仍完好存在。
	if _, found, err := svc.store.GetRun(ctx, oldRun.ID); err != nil || !found {
		t.Fatalf("SaveProjectCheckpoint must NEVER delete conversation data before Finalize: found=%v err=%v", found, err)
	}
	if _, found, err := svc.store.GetProjectCheckpoint(ctx, "u1", projectID, conversationID); err != nil || !found {
		t.Fatalf("existing checkpoint must remain untouched until Finalize: found=%v err=%v", found, err)
	}

	// 放行旧进程退出：Finalize 正常清理会话数据并将墓碑置 deleted。
	session.allowExit()
	select {
	case outcome := <-deleteResult:
		if outcome.err != nil || outcome.deleted != 1 {
			t.Fatalf("DeleteConversation should finalize cleanly: deleted=%d err=%v", outcome.deleted, outcome.err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("DeleteConversation 未完成")
	}
	assertRunDataRemoved(t, svc, oldRun.ID)
	// 重复删除幂等返回 0，且墓碑持续阻止复用。
	if again, err := svc.DeleteConversation(ctx, "u1", projectID, conversationID); err != nil || again != 0 {
		t.Fatalf("repeat delete should return 0: deleted=%d err=%v", again, err)
	}
}

// TestDeleteProjectPurgesCanvasAgentProfiles 验证画布删除（PurgeProjectsInTx / DeleteProjectsDataTx）
// 同时清理画布级 agent_profiles 与 agent_conversation_deletions，保留用户级与其他画布的 agent_profiles。
func TestDeleteProjectPurgesCanvasAgentProfiles(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	now := time.Now().UTC()

	profiles := []agentmodel.AgentProfile{
		{ID: "prof-user", UserID: "u1", Scope: agentdto.AgentProfileScopeUser, CanvasID: "", Content: "用户全局偏好", Revision: 1, CreatedAt: now, UpdatedAt: now},
		{ID: "prof-p1", UserID: "u1", Scope: agentdto.AgentProfileScopeCanvas, CanvasID: "p1", Content: "画布1偏好", Revision: 1, CreatedAt: now, UpdatedAt: now},
		{ID: "prof-p2", UserID: "u1", Scope: agentdto.AgentProfileScopeCanvas, CanvasID: "p2", Content: "画布2偏好", Revision: 1, CreatedAt: now, UpdatedAt: now},
		{ID: "prof-u2-p1", UserID: "u2", Scope: agentdto.AgentProfileScopeCanvas, CanvasID: "p1", Content: "他人画布偏好", Revision: 1, CreatedAt: now, UpdatedAt: now},
	}
	for i := range profiles {
		if err := svc.store.DB().WithContext(ctx).Create(&profiles[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.store.DB().WithContext(ctx).Create(&agentmodel.ConversationDeletion{
		ID: "del-p1", UserID: "u1", ProjectID: "p1", ConversationID: "c1", State: agentmodel.ConversationDeletionStateDeleted, CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.store.Transaction(ctx, func(tx *repository.Store) error {
		return PurgeProjectsInTx(ctx, tx.DB(), "u1", []string{"p1"})
	}); err != nil {
		t.Fatalf("PurgeProjectsInTx failed: %v", err)
	}

	var remainingIDs []string
	if err := svc.store.DB().WithContext(ctx).Model(&agentmodel.AgentProfile{}).Order("id ASC").Pluck("id", &remainingIDs).Error; err != nil {
		t.Fatal(err)
	}
	if len(remainingIDs) != 3 {
		t.Fatalf("expected 3 remaining profiles (user + p2 + u2/p1), got %v", remainingIDs)
	}
	for _, id := range remainingIDs {
		if id == "prof-p1" {
			t.Fatalf("canvas profile prof-p1 must be purged: %v", remainingIDs)
		}
	}
	var delCount int64
	svc.store.DB().WithContext(ctx).Model(&agentmodel.ConversationDeletion{}).Where("user_id = ? AND project_id = ?", "u1", "p1").Count(&delCount)
	if delCount != 0 {
		t.Fatalf("conversation deletions of purged project should be removed, got %d", delCount)
	}
}

func TestDeleteConversationRequiresActiveAccountAndBlocksProjectPurgeWithUnresolvedPayment(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	guard := &fakeUserGuard{active: false}
	ports.UserGuard = guard
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	insertConversationRunWithArtifacts(t, svc, newConversationRun("run-guard", "u1", "p1", "c-guard"))
	if _, err := svc.DeleteConversation(ctx, "u1", "p1", "c-guard"); err == nil {
		t.Fatal("disabled account must not delete conversations")
	} else if appErr, ok := err.(*kernel.AppError); !ok || string(appErr.Reason) != accountDisabledCode {
		t.Fatalf("disabled account delete should return account_disabled, got %#v", err)
	}
	assertRunDataKept(t, svc, "run-guard")

	guard.setActive(true)
	seedActionCard(t, svc, "intent-purge", "u1", "p1", "c-guard", "media", "unconfirmed", "approved")
	err := svc.store.Transaction(ctx, func(tx *repository.Store) error {
		return PurgeProjectsInTx(ctx, tx.DB(), "u1", []string{"p1"})
	})
	if appErr, ok := err.(*kernel.AppError); !ok || appErr.Reason != kernel.ReasonAgentPaymentUnresolved {
		t.Fatalf("project purge with unresolved paid attempt should be rejected: %#v", err)
	}
	assertRunDataKept(t, svc, "run-guard")
}

type accessCheckingFakeCanvas struct {
	*fakeCanvas
	accessCalls int
	accessErr   error
}

func (c *accessCheckingFakeCanvas) CheckProjectAccess(_ context.Context, _ string, projectID string) error {
	c.accessCalls++
	if c.accessErr != nil {
		return c.accessErr
	}
	if c.project.ID != projectID {
		return kernel.Forbidden("无权访问该画布")
	}
	return nil
}

func TestDeleteConversationChecksProjectAccessAndPreservesDeletingTombstoneAfterCancel(t *testing.T) {
	t.Run("rejects_unauthorized_project_before_tombstone", func(t *testing.T) {
		ports, _, _, baseCanvas, _, _ := newTestPorts()
		accessCanvas := &accessCheckingFakeCanvas{fakeCanvas: baseCanvas, accessErr: kernel.Forbidden("无权访问画布")}
		ports.Canvas = accessCanvas
		_, svc := newTestService(t, ports)
		ctx := context.Background()

		insertConversationRunWithArtifacts(t, svc, newConversationRun("run-unauth-del", "u1", "p-other", "c-unauth"))
		deleted, err := svc.DeleteConversation(ctx, "u1", "p-other", "c-unauth")
		var appErr *kernel.AppError
		if deleted != 0 || !errors.As(err, &appErr) || appErr.Status != 403 {
			t.Fatalf("unauthorized DeleteConversation must fail with 403, got deleted=%d err=%#v", deleted, err)
		}
		if accessCanvas.accessCalls != 1 || accessCanvas.projectCalls() != 0 {
			t.Fatalf("expected 1 CheckProjectAccess and 0 GetProject, got access=%d get=%d", accessCanvas.accessCalls, accessCanvas.projectCalls())
		}
		if hasTombstone, tombErr := svc.store.IsConversationDeleted(ctx, "u1", "p-other", "c-unauth"); tombErr != nil || hasTombstone {
			t.Fatalf("rejected delete must not create tombstone: has=%v err=%v", hasTombstone, tombErr)
		}
		assertRunDataKept(t, svc, "run-unauth-del")
	})

	t.Run("keeps_deleting_tombstone_when_finalize_fails_after_active_run_cancelled", func(t *testing.T) {
		ports, _, _, _, _, _ := newTestPorts()
		_, svc := newTestService(t, ports)
		svc.closed.Store(true)
		ctx := context.Background()

		activeRun := insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
			run.ID = "run-cancel-half"
			run.IdempotencyKey = "idem-cancel-half"
			run.ProjectID = "p1"
			run.ConversationID = "c-half"
		})
		// 注入一次性删除失败：当 FinalizeConversationDeletion 删除 agent_runs 时返回错误，
		// 模拟活跃 Run 已被取消但最终清理失败的场景，验证 deleting 墓碑绝不被撤销。
		const cbName = "test_fail_finalize_after_cancel"
		if err := svc.store.DB().Callback().Delete().Before("gorm:delete").Register(cbName, func(tx *gorm.DB) {
			if tx.Statement != nil && tx.Statement.Table == "agent_runs" {
				_ = tx.AddError(errors.New("injected finalize db failure"))
			}
		}); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = svc.store.DB().Callback().Delete().Remove(cbName) }()

		if _, err := svc.DeleteConversation(ctx, "u1", "p1", "c-half"); err == nil {
			t.Fatal("expected injected finalize error")
		}
		// 活跃 Run 已被取消。
		gotRun, found, err := svc.store.GetRun(ctx, activeRun.ID)
		if err != nil || !found || gotRun.Status != agentdto.RunStatusCancelled {
			t.Fatalf("expected active run cancelled before finalize failure, got found=%v run=%+v err=%v", found, gotRun, err)
		}
		// deleting 墓碑必须保留，阻止半状态会话被继续写入复活！
		if deleted, err := svc.store.IsConversationDeleted(ctx, "u1", "p1", "c-half"); err != nil || !deleted {
			t.Fatalf("deleting tombstone must be preserved after active run cancel failure: deleted=%v err=%v", deleted, err)
		}
	})
}

// blockingRuntimeSession 模拟旧会话 Run 进程在 DeleteConversation 等待停止窗口内保持存活，
// 用于可控地在删除期间验证墓碑对并发写入的拒绝与零误删语义。
type blockingRuntimeSession struct {
	mu         sync.Mutex
	wait       chan struct{}
	waiting    chan struct{}
	release    chan struct{}
	cancelOnce sync.Once
	waitOnce   sync.Once
}

func newBlockingRuntimeSession() *blockingRuntimeSession {
	return &blockingRuntimeSession{
		wait:    make(chan struct{}),
		waiting: make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (s *blockingRuntimeSession) Events() <-chan runtime.NDJSONLine { return nil }
func (s *blockingRuntimeSession) Wait() error {
	s.waitOnce.Do(func() { close(s.waiting) })
	<-s.wait
	return nil
}
func (s *blockingRuntimeSession) Cancel() {
	s.cancelOnce.Do(func() { close(s.release) })
}
func (s *blockingRuntimeSession) PID() int { return 4242 }

func (s *blockingRuntimeSession) allowExit() {
	s.mu.Lock()
	select {
	case <-s.wait:
	default:
		close(s.wait)
	}
	s.mu.Unlock()
}

type blockingRuntimeRunner struct {
	mu       sync.Mutex
	sessions map[string]*blockingRuntimeSession
}

func newBlockingRuntimeRunner() *blockingRuntimeRunner {
	return &blockingRuntimeRunner{sessions: map[string]*blockingRuntimeSession{}}
}

func (r *blockingRuntimeRunner) register(runID string) *blockingRuntimeSession {
	session := newBlockingRuntimeSession()
	r.mu.Lock()
	r.sessions[runID] = session
	r.mu.Unlock()
	return session
}

func (r *blockingRuntimeRunner) StartSession(context.Context, runtime.Request) (runtime.Session, error) {
	return nil, errors.New("blockingRuntimeRunner 不启动新进程")
}

func (r *blockingRuntimeRunner) ActiveSession(runID string) (runtime.Session, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	session, ok := r.sessions[runID]
	if !ok || session == nil {
		return nil, false
	}
	return session, true
}

func (r *blockingRuntimeRunner) Shutdown() {}
