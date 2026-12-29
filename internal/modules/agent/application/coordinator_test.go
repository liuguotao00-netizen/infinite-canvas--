package application

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/runtime"
	"mfncanvas/internal/platform/kernel"
)

type testBridgePort struct {
	mu     sync.Mutex
	opened int
	closed int
}

func (p *testBridgePort) Open(_ context.Context, _ agentdto.RunLeaseFence, _ BridgeHandler, _ func()) (BridgeSession, error) {
	p.mu.Lock()
	p.opened++
	p.mu.Unlock()
	return BridgeSession{
		URL: "http://127.0.0.1:1", Token: "bridge-token",
		Close: func() {
			p.mu.Lock()
			p.closed++
			p.mu.Unlock()
		},
	}, nil
}

func (p *testBridgePort) RenewRunSession(_ context.Context, _ string) error {
	return nil
}

func (p *testBridgePort) counts() (int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.opened, p.closed
}

func writeFakeNodeScript(t *testing.T, body string) string {
	t.Helper()
	script := filepath.Join(t.TempDir(), "fake-node.mjs")
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return script
}

func TestCreateRunIdempotencyRevisionAndQueries(t *testing.T) {
	ports, _, _, canvas, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	req := agentdto.CreateRunRequest{
		ConversationID: "c1", ProjectID: "p1", Prompt: "请读取画布", IdempotencyKey: "idem-create-1",
		ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, TextThinkingLevel: "high",
		MaxCredits: 100, MaxSteps: 3,
	}
	first, err := svc.CreateRun(ctx, "u1", req)
	if err != nil {
		t.Fatal(err)
	}
	if first.Run.ID == "" || first.Run.Status != agentdto.RunStatusQueued || first.Cursor != 1 {
		t.Fatalf("unexpected create response: %+v", first)
	}
	if first.Run.ThinkingLevel != "high" || first.Run.MaxSteps != 3 {
		t.Fatalf("run config not persisted: %+v", first.Run)
	}
	second, err := svc.CreateRun(ctx, "u1", req)
	if err != nil || second.Run.ID != first.Run.ID {
		t.Fatalf("idempotent replay should return same run: %+v err=%v", second, err)
	}
	conflictReq := req
	conflictReq.Prompt = "不同的请求"
	if _, err := svc.CreateRun(ctx, "u1", conflictReq); err == nil {
		t.Fatal("same idempotency key with different request must conflict")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonIdempotencyKeyConflict {
			t.Fatalf("expected idempotency conflict, got %v", err)
		}
	}
	revisionReq := req
	revisionReq.IdempotencyKey = "idem-create-2"
	revisionReq.ExpectedRevision = canvas.project.Revision + 10
	if _, err := svc.CreateRun(ctx, "u1", revisionReq); err == nil {
		t.Fatal("expected revision conflict")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasRevisionConflict {
			t.Fatalf("expected canvas revision conflict, got %v", err)
		}
	}
	runs, err := svc.ListRuns(ctx, "u1", "p1", "c1")
	if err != nil || len(runs) != 1 || runs[0].ID != first.Run.ID {
		t.Fatalf("list runs wrong: %+v err=%v", runs, err)
	}
	if _, err := svc.GetRun(ctx, "other-user", first.Run.ID); err == nil {
		t.Fatal("other user must not read run")
	}
}

func TestCancelRunIsIdempotentAndCancelsActiveTask(t *testing.T) {
	ports, _, _, _, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.ActiveTaskID = "task-active-1"
	})
	ctx := context.Background()
	snapshot, err := svc.CancelRun(ctx, "u1", testRunID)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Status != agentdto.RunStatusCancelled || snapshot.CompletedAt == nil {
		t.Fatalf("run should be cancelled: %+v", snapshot)
	}
	// 停止 Agent 仅结束编排，绝不取消已提交的画布媒体任务（MediaTaskPort 已物理移除 CancelTask）。
	_ = media
	eventCount := len(eventsForRun(t, svc, testRunID))
	if eventCount < 2 {
		t.Fatalf("cancel should append run_status + run_cancelled, got %d", eventCount)
	}
	// 重复取消幂等，不追加新事件。
	again, err := svc.CancelRun(ctx, "u1", testRunID)
	if err != nil || again.Status != agentdto.RunStatusCancelled {
		t.Fatalf("repeat cancel failed: %+v err=%v", again, err)
	}
	if len(eventsForRun(t, svc, testRunID)) != eventCount {
		t.Fatal("repeat cancel must not append extra events")
	}
}

func TestFullRunWithFakeNodeCompletesAndPersistsSnapshot(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	bridgePort := &testBridgePort{}
	script := writeFakeNodeScript(t, `
await new Promise((resolve) => setTimeout(resolve, 20));
process.stdout.write(JSON.stringify({ type: "session_snapshot", sessionJsonl: "{\"type\":\"session\",\"version\":3}\n" }) + "\n");
process.stdout.write(JSON.stringify({ type: "settled", aborted: false }) + "\n");
`)
	manager := runtime.NewManager(runtime.Config{
		NodeBinary: "node", RuntimeScript: script, MaxProcesses: 2, QueueTimeout: time.Second,
		NodeMemoryMB: 128, RunTempRoot: t.TempDir(),
	})
	ports.Runtime.Bridge = bridgePort
	ports.Runtime.Processes = manager
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	created, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ConversationID: "c1", ProjectID: "p1", Prompt: "你好", IdempotencyKey: "idem-full",
		ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, func() bool {
		run, found, err := svc.store.GetRun(ctx, created.Run.ID)
		return err == nil && found && run.Status == agentdto.RunStatusCompleted
	}, "run should complete via fake node")
	run, _, _ := svc.store.GetRun(ctx, created.Run.ID)
	if run.ErrorCode != "" || run.CompletedAt == nil {
		t.Fatalf("completed run state wrong: %+v", run)
	}
	kinds := map[string]int{}
	for _, event := range eventsForRun(t, svc, created.Run.ID) {
		kinds[event.Kind]++
	}
	for _, required := range []string{"run_status", "run_completed"} {
		if kinds[required] == 0 {
			t.Fatalf("missing event %s in %v", required, kinds)
		}
	}
	session, found, err := svc.store.LatestPiSessionByRun(ctx, created.Run.ID)
	if err != nil || !found || session.SessionJSONL == "" {
		t.Fatalf("pi session snapshot not persisted: %+v err=%v", session, err)
	}
	waitFor(t, 2*time.Second, func() bool {
		opened, closed := bridgePort.counts()
		return opened == 1 && closed == 1
	}, "bridge should close after run completes")
}

func TestCancelRunningRunKillsNodeProcess(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	bridgePort := &testBridgePort{}
	script := writeFakeNodeScript(t, `
process.stdout.write(JSON.stringify({ type: "ready" }) + "\n");
setTimeout(() => process.exit(0), 60000);
`)
	manager := runtime.NewManager(runtime.Config{
		NodeBinary: "node", RuntimeScript: script, MaxProcesses: 1, QueueTimeout: time.Second,
		NodeMemoryMB: 128, RunTempRoot: t.TempDir(),
	})
	ports.Runtime.Bridge = bridgePort
	ports.Runtime.Processes = manager
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	created, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ConversationID: "c1", ProjectID: "p1", Prompt: "长任务", IdempotencyKey: "idem-cancel-run",
		ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, func() bool {
		return func() bool {
			proc, exists := manager.ActiveProcess(created.Run.ID)
			return exists && proc != nil
		}()
	}, "fake node should be running")
	snapshot, err := svc.CancelRun(ctx, "u1", created.Run.ID)
	if err != nil || snapshot.Status != agentdto.RunStatusCancelled {
		t.Fatalf("cancel failed: %+v err=%v", snapshot, err)
	}
	waitFor(t, 5*time.Second, func() bool { return manager.ActiveCount() == 0 }, "node process should be killed after cancel")
	run, _, _ := svc.store.GetRun(ctx, created.Run.ID)
	if run.Status != agentdto.RunStatusCancelled {
		t.Fatalf("run should remain cancelled: %+v", run)
	}
}

func TestRecoveryLeaseTakeoverAndActiveLeaseGuard(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	bridgePort := &testBridgePort{}
	script := writeFakeNodeScript(t, `process.stdout.write(JSON.stringify({ type: "settled", aborted: false }) + "\n");`)
	manager := runtime.NewManager(runtime.Config{
		NodeBinary: "node", RuntimeScript: script, MaxProcesses: 2, QueueTimeout: time.Second,
		NodeMemoryMB: 128, RunTempRoot: t.TempDir(),
	})
	ports.Runtime.Bridge = bridgePort
	ports.Runtime.Processes = manager
	_, svc := newTestService(t, ports)
	ctx := context.Background()

	// 过期租约的 Run 应被新实例以更高 epoch 接管并完成。
	expired := time.Now().UTC().Add(-time.Minute)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.ID = "run-expired"
		run.IdempotencyKey = "idem-expired"
		run.LeaseOwner = "dead-instance"
		run.LeaseEpoch = 3
		run.LeaseExpiresAt = &expired
	})
	svc.recoverRun("run-expired")
	waitFor(t, 5*time.Second, func() bool {
		run, found, err := svc.store.GetRun(ctx, "run-expired")
		return err == nil && found && run.Status == agentdto.RunStatusCompleted
	}, "expired run should be recovered and completed")
	recovered, _, _ := svc.store.GetRun(ctx, "run-expired")
	if recovered.LeaseEpoch != 4 || recovered.LeaseOwner != "test-instance" {
		t.Fatalf("takeover should increment epoch and set new owner: %+v", recovered)
	}

	// 有效租约不被本实例抢占。
	future := time.Now().UTC().Add(time.Minute)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.ID = "run-valid-lease"
		run.IdempotencyKey = "idem-valid"
		run.LeaseOwner = "other-instance"
		run.LeaseEpoch = 7
		run.LeaseExpiresAt = &future
	})
	svc.recoverRun("run-valid-lease")
	time.Sleep(150 * time.Millisecond)
	guarded, _, _ := svc.store.GetRun(ctx, "run-valid-lease")
	if guarded.Status != agentdto.RunStatusRunning || guarded.LeaseOwner != "other-instance" || guarded.LeaseEpoch != 7 {
		t.Fatalf("valid lease must not be stolen: %+v", guarded)
	}
}

func TestCleanupWorkerAndPrivacyDeletion(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	old := time.Now().UTC().Add(-48 * time.Hour)
	run := &agentdto.AgentRun{
		ID: "run-old", UserID: "u1", ProjectID: "p1", ConversationID: "c-old", Status: agentdto.RunStatusCompleted,
		IdempotencyKey: "idem-old", RequestHash: "hash", Revision: 1, StateJSON: `{"prompt":"secret"}`,
		CreatedAt: old, UpdatedAt: old,
	}
	if err := svc.store.CreateRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.AppendEvent(ctx, &agentdto.AgentRunEvent{RunID: run.ID, Sequence: 1, Kind: "run_status", PayloadJSON: "{}", CreatedAt: old}); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.CreatePiSession(ctx, &agentmodel.AgentPiSession{ID: "ps-old", ConversationID: "c-old", RunID: run.ID, Revision: 1, SessionJSONL: "old", CreatedAt: old, UpdatedAt: old}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.store.CreateToolCall(ctx, &agentdto.AgentToolCall{ID: "tc-old", RunID: run.ID, CallID: "c1", ToolName: "get_node", Status: "completed", CreatedAt: old, UpdatedAt: old}); err != nil {
		t.Fatal(err)
	}
	svc.cfg.RunRetention = time.Hour
	svc.cleanupOnce(ctx)
	if events := eventsForRun(t, svc, run.ID); len(events) != 0 {
		t.Fatalf("events should be cleaned, got %d", len(events))
	}
	cleaned, found, _ := svc.store.GetRun(ctx, run.ID)
	if !found || cleaned.StateJSON != "" {
		t.Fatalf("run should be archived with cleared state: %+v", cleaned)
	}
	// 隐私删除：删除会话相关 run 与全部数据。
	if _, err := svc.store.CreateToolCall(ctx, &agentdto.AgentToolCall{ID: "tc-old-2", RunID: run.ID, CallID: "c2", ToolName: "get_node", Status: "completed", CreatedAt: old, UpdatedAt: old}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteConversationData(ctx, "u1", "p1", "c-old"); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := svc.store.GetRun(ctx, run.ID); found {
		t.Fatal("run should be removed by privacy deletion")
	}
	if _, found, _ := svc.store.GetToolCall(ctx, run.ID, "c2"); found {
		t.Fatal("tool call should be removed by privacy deletion")
	}
}

func TestConcurrentRunsRespectGateAndUniqueEventSequences(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	bridgePort := &testBridgePort{}
	script := writeFakeNodeScript(t, `
await new Promise((resolve) => setTimeout(resolve, 150));
process.stdout.write(JSON.stringify({ type: "settled", aborted: false }) + "\n");
`)
	manager := runtime.NewManager(runtime.Config{
		NodeBinary: "node", RuntimeScript: script, MaxProcesses: 2, QueueTimeout: 5 * time.Second,
		NodeMemoryMB: 128, RunTempRoot: t.TempDir(),
	})
	ports.Runtime.Bridge = bridgePort
	ports.Runtime.Processes = manager
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	ids := make([]string, 0, 4)
	for i := 0; i < 4; i++ {
		created, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
			ConversationID: "c1", ProjectID: "p1", Prompt: "并发任务", IdempotencyKey: "idem-load-" + string(rune('a'+i)),
			ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200,
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, created.Run.ID)
	}
	waitFor(t, 15*time.Second, func() bool {
		for _, id := range ids {
			run, found, err := svc.store.GetRun(ctx, id)
			if err != nil || !found || run.Status != agentdto.RunStatusCompleted {
				return false
			}
		}
		return true
	}, "all concurrent runs should complete")
	for _, id := range ids {
		events := eventsForRun(t, svc, id)
		if len(events) == 0 {
			t.Fatalf("run %s has no events", id)
		}
		var prev int64
		for _, event := range events {
			if event.Sequence <= prev {
				t.Fatalf("run %s event sequence not strictly increasing: prev=%d got=%d", id, prev, event.Sequence)
			}
			prev = event.Sequence
		}
		if prev != int64(len(events)) {
			t.Fatalf("run %s event sequences not contiguous: last=%d count=%d", id, prev, len(events))
		}
	}
}

func TestNodeCrashMarksRunFailed(t *testing.T) {
	ports, _, _, _, _, _ := newTestPorts()
	bridgePort := &testBridgePort{}
	script := writeFakeNodeScript(t, `
process.stderr.write("fake node crash\n");
process.exit(3);
`)
	manager := runtime.NewManager(runtime.Config{
		NodeBinary: "node", RuntimeScript: script, MaxProcesses: 1, QueueTimeout: time.Second,
		NodeMemoryMB: 128, RunTempRoot: t.TempDir(),
	})
	ports.Runtime.Bridge = bridgePort
	ports.Runtime.Processes = manager
	_, svc := newTestService(t, ports)
	ctx := context.Background()
	created, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ConversationID: "c1", ProjectID: "p1", Prompt: "崩溃", IdempotencyKey: "idem-crash",
		ModelSelection: agentdto.ModelSelection{LogicalModelID: "logical-1"}, MaxCredits: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, func() bool {
		run, found, err := svc.store.GetRun(ctx, created.Run.ID)
		return err == nil && found && run.Status == agentdto.RunStatusFailed
	}, "node crash should mark run failed")
	run, _, _ := svc.store.GetRun(ctx, created.Run.ID)
	if run.ErrorCode != "runtime_crashed" && run.ErrorCode != "runtime_error" {
		t.Fatalf("unexpected crash error code: %+v", run)
	}
	hasFailedEvent := false
	for _, event := range eventsForRun(t, svc, created.Run.ID) {
		if event.Kind == "run_failed" {
			hasFailedEvent = true
		}
	}
	if !hasFailedEvent {
		t.Fatal("run_failed event missing")
	}
}

var _ = gorm.ErrRecordNotFound
