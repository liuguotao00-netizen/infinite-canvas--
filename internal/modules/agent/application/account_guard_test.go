package application

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/runtime"
	"mfncanvas/internal/platform/kernel"
)

type fakeUserGuard struct {
	mu     sync.Mutex
	active bool
	err    error
	calls  int
}

func (f *fakeUserGuard) IsUserActive(context.Context, string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.active, f.err
}

func (f *fakeUserGuard) setActive(active bool) {
	f.mu.Lock()
	f.active = active
	f.mu.Unlock()
}

type fakeRuntimeSession struct {
	mu       sync.Mutex
	canceled bool
	wait     chan struct{}
	once     sync.Once
}

func newFakeRuntimeSession() *fakeRuntimeSession {
	return &fakeRuntimeSession{wait: make(chan struct{})}
}

func (s *fakeRuntimeSession) Events() <-chan runtime.NDJSONLine { return nil }
func (s *fakeRuntimeSession) Wait() error {
	<-s.wait
	return nil
}
func (s *fakeRuntimeSession) Cancel() {
	s.once.Do(func() {
		s.mu.Lock()
		s.canceled = true
		s.mu.Unlock()
		close(s.wait)
	})
}
func (s *fakeRuntimeSession) PID() int { return 1 }

func (s *fakeRuntimeSession) wasCanceled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.canceled
}

type fakeRuntimeRunner struct {
	mu       sync.Mutex
	sessions map[string]*fakeRuntimeSession
	started  int
}

func newFakeRuntimeRunner() *fakeRuntimeRunner {
	return &fakeRuntimeRunner{sessions: map[string]*fakeRuntimeSession{}}
}

func (f *fakeRuntimeRunner) StartSession(context.Context, runtime.Request) (runtime.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started++
	return newFakeRuntimeSession(), nil
}

func (f *fakeRuntimeRunner) ActiveSession(runID string) (runtime.Session, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sess, ok := f.sessions[runID]
	return sess, ok
}

func (f *fakeRuntimeRunner) Shutdown() {}

func (f *fakeRuntimeRunner) startedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.started
}

func TestDisabledAccountBlocksModelToolAndApprovalSideEffects(t *testing.T) {
	ctx := context.Background()
	t.Run("model step is rejected without creating model task or canceling in-flight task", func(t *testing.T) {
		ports, modelStep, _, _, media, _ := newTestPorts()
		guard := &fakeUserGuard{active: false}
		ports.UserGuard = guard
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) { run.ActiveTaskID = "task-inflight" })
		resp, err := svc.HandleModel(ctx, testFence(testRunID), agentdto.BridgeModelRequest{
			ProtocolVersion: 1, RunID: testRunID,
			Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"继续"}`)},
		})
		if err != nil {
			t.Fatalf("disabled account model step should return bridge error, got %v", err)
		}
		if resp.ErrorCode != accountDisabledCode || resp.Retryable {
			t.Fatalf("disabled account model response=%+v", resp)
		}
		if len(modelStep.snapshot()) != 0 {
			t.Fatalf("disabled account must not call model step port: %d", len(modelStep.snapshot()))
		}
		if len(media.canceled) != 0 {
			t.Fatalf("in-flight media task must only be reconciled, not canceled: %+v", media.canceled)
		}
		run, found, err := svc.store.GetRun(ctx, testRunID)
		if err != nil || !found || run.Status != agentdto.RunStatusCancelled || run.ErrorCode != accountDisabledCode || run.ActiveTaskID != "" {
			t.Fatalf("run should be cancelled without touching task: run=%+v found=%v err=%v", run, found, err)
		}
	})

	t.Run("write tool and media tool are rejected without canvas write, approval or task", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		guard := &fakeUserGuard{active: false}
		ports.UserGuard = guard
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		addImageNode(canvas)
		writeResp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: testRunID, CallID: "disabled-write", Name: "create_text_node",
			Arguments: json.RawMessage(`{"title":"草稿","content":"正文","sourceNodeIds":[]}`),
		})
		if err != nil || writeResp.Details["code"] != accountDisabledCode || !writeResp.Terminate || !writeResp.IsError {
			t.Fatalf("disabled write tool response=%+v err=%v", writeResp, err)
		}
		if canvas.applyCount() != 0 {
			t.Fatalf("disabled account must not write canvas: %d", canvas.applyCount())
		}
		// 新建一个活跃 Run 验证媒体工具同样在审批/任务前被拒绝。
		insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
			run.ID = "run-disabled-media"
			run.IdempotencyKey = "idem-disabled-media"
		})
		mediaResp, err := svc.HandleTool(ctx, testFence("run-disabled-media"), agentdto.BridgeToolRequest{
			ProtocolVersion: 1, RunID: "run-disabled-media", CallID: "disabled-media", Name: "generate_image",
			Arguments: json.RawMessage(`{"nodeId":"img1","prompt":"海报","sourceNodeIds":[]}`),
		})
		if err != nil || mediaResp.Details["code"] != accountDisabledCode || !mediaResp.Terminate {
			t.Fatalf("disabled media tool response=%+v err=%v", mediaResp, err)
		}
		rows, cardsErr := svc.store.ActionCards(ctx, "u1", "p1", "c1", "")
		if cardsErr != nil || len(rows) != 0 || len(media.requests) != 0 || len(media.canceled) != 0 {
			t.Fatalf("disabled account must not stage actions or tasks: cards=%+v media=%+v err=%v", rows, media.requests, cardsErr)
		}
	})

	t.Run("approval execution and platform proposal are rejected after deactivation", func(t *testing.T) {
		ports, _, _, canvas, media, _ := newTestPorts()
		guard := &fakeUserGuard{active: true}
		ports.UserGuard = guard
		_, svc := newTestService(t, ports)
		insertActiveRun(t, svc, nil)
		addImageNode(canvas)
		card := proposeMediaCard(t, svc)
		guard.setActive(false)
		_, decideErr := svc.DecideAction(ctx, "u1", agentdto.ActionDecision{
			ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID, Version: card.Intent.Version,
			Digest: card.Intent.Digest, Key: "disabled-approve", Decision: "approved",
		})
		if decideErr == nil {
			t.Fatal("disabled account approval must be rejected")
		}
		var appErr *kernel.AppError
		if !errors.As(decideErr, &appErr) || appErr.Reason != kernel.ReasonAccountDisabled {
			t.Fatalf("approval rejection reason=%v", decideErr)
		}
		if len(media.requests) != 0 {
			t.Fatalf("disabled account approval must not create task: %+v", media.requests)
		}
		if _, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
			ProjectID: "p1", ConversationID: "c1", Execution: "exec-disabled", CallID: "call-disabled",
			Name: "update_node", Args: map[string]any{"nodeId": "n1", "title": "新标题"},
		}); err == nil {
			t.Fatal("disabled account platform proposal must be rejected")
		}
		if _, err := svc.ConversationWork(ctx, "u1", agentdto.WorkRequest{Project: "p1", Conversation: "c1"}, "propose"); err == nil {
			t.Fatal("disabled account work mutation must be rejected")
		}
	})
}

func TestDisabledAccountGuardErrorFailsClosed(t *testing.T) {
	ports, modelStep, _, _, _, _ := newTestPorts()
	ports.UserGuard = &fakeUserGuard{active: true, err: errors.New("user table unavailable")}
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	if _, err := svc.HandleModel(context.Background(), testFence(testRunID), agentdto.BridgeModelRequest{
		ProtocolVersion: 1, RunID: testRunID,
		Messages: []json.RawMessage{json.RawMessage(`{"role":"user","content":"继续"}`)},
	}); err == nil {
		t.Fatal("account guard read failure must fail closed")
	}
	if len(modelStep.snapshot()) != 0 {
		t.Fatalf("guard failure must not call model port: %+v", modelStep.snapshot())
	}
	if _, err := svc.HandleTool(context.Background(), testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "guard-error", Name: "get_canvas_summary",
	}); err == nil {
		t.Fatal("account guard read failure must fail tool execution closed")
	}
	run, found, err := svc.store.GetRun(context.Background(), testRunID)
	if err != nil || !found || run.Status != agentdto.RunStatusRunning {
		t.Fatalf("guard read failure should leave run untouched for retry: run=%+v found=%v err=%v", run, found, err)
	}
}

func TestSuspendUserRunsInTxCancelsRunsClosesWaitsAndKeepsInflightTasks(t *testing.T) {
	ctx := context.Background()
	ports, modelStep, _, _, media, _ := newTestPorts()
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) { run.ActiveTaskID = "task-inflight" })
	resp, err := svc.HandleTool(ctx, testFence(testRunID), agentdto.BridgeToolRequest{
		ProtocolVersion: 1, RunID: testRunID, CallID: "suspend-wait", Name: "create_text_node",
		Arguments: json.RawMessage(`{"title":"草稿","content":"正文","sourceNodeIds":[]}`),
	})
	if err != nil || resp.Details["code"] != agentdto.ToolPendingWaitingApproval {
		t.Fatalf("stage approval waiting failed: %+v err=%v", resp, err)
	}
	var runIDs []string
	if err := svc.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var suspendErr error
		runIDs, suspendErr = SuspendUserRunsInTx(ctx, tx, "u1")
		return suspendErr
	}); err != nil {
		t.Fatalf("SuspendUserRunsInTx failed: %v", err)
	}
	if len(runIDs) != 1 || runIDs[0] != testRunID {
		t.Fatalf("captured run ids=%v", runIDs)
	}
	run, found, err := svc.store.GetRun(ctx, testRunID)
	if err != nil || !found || run.Status != agentdto.RunStatusCancelled || run.ErrorCode != accountDisabledCode || run.WaitingCallID != "" || run.LeaseOwner != "" {
		t.Fatalf("run after suspend=%+v found=%v err=%v", run, found, err)
	}
	var waiting agentmodel.WaitingCall
	if err := svc.store.DB().WithContext(ctx).Where("run_id = ?", testRunID).First(&waiting).Error; err != nil {
		t.Fatalf("load waiting call: %v", err)
	}
	if waiting.Status != agentdto.WaitingCallStatusCancelled {
		t.Fatalf("waiting call should be cancelled, got %+v", waiting)
	}
	call, found, err := svc.store.GetToolCall(ctx, testRunID, "suspend-wait")
	if err != nil || !found || call.Status != agentdto.ToolStatusDeferred {
		t.Fatalf("pending tool call should be deferred, got %+v found=%v err=%v", call, found, err)
	}
	if len(modelStep.snapshot()) != 0 || len(media.requests) != 0 || len(media.canceled) != 0 {
		t.Fatalf("suspend must not run model, create or cancel tasks: model=%d media=%+v cancel=%+v", len(modelStep.snapshot()), media.requests, media.canceled)
	}
	// 再次事务内调用幂等：终态 Run 不再返回待停止身份。
	if err := svc.store.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		again, suspendErr := SuspendUserRunsInTx(ctx, tx, "u1")
		if suspendErr != nil {
			return suspendErr
		}
		if len(again) != 0 {
			t.Fatalf("terminal run should not be suspended again: %v", again)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRecoveryCancelsDisabledAccountRunsWithoutStartingRuntimeOrReplayingApproval(t *testing.T) {
	ctx := context.Background()
	ports, _, _, canvas, media, _ := newTestPorts()
	guard := &fakeUserGuard{active: true}
	ports.UserGuard = guard
	ports.Bridge = &testBridgePort{}
	runner := newFakeRuntimeRunner()
	ports.Processes = runner
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, nil)
	addImageNode(canvas)
	card := proposeMediaCard(t, svc)
	if err := svc.store.DecideAction(ctx, "u1", agentdto.ActionDecision{
		ProjectID: "p1", ConversationID: "c1", ApprovalID: card.Approval.ID, Version: card.Intent.Version,
		Digest: card.Intent.Digest, Key: "replay-disabled", Decision: "approved",
	}, "approved", time.Now().UTC()); err != nil {
		t.Fatalf("seed approved action: %v", err)
	}
	guard.setActive(false)
	svc.scanActiveRuns(ctx)
	if len(media.requests) != 0 || len(media.canceled) != 0 {
		t.Fatalf("recovery must not replay disabled account approval or cancel task: requests=%+v canceled=%+v", media.requests, media.canceled)
	}
	if runner.startedCount() != 0 || ports.Bridge.(*testBridgePort).opened != 0 {
		t.Fatalf("recovery must not start runtime for disabled account: started=%d", runner.startedCount())
	}
	run, found, err := svc.store.GetRun(ctx, testRunID)
	if err != nil || !found || run.Status != agentdto.RunStatusCancelled || run.ErrorCode != accountDisabledCode {
		t.Fatalf("recovery should cancel disabled account run: run=%+v found=%v err=%v", run, found, err)
	}
}

func TestExecuteRunChecksAccountBeforeStartingRuntime(t *testing.T) {
	ctx := context.Background()
	ports, modelStep, _, _, media, _ := newTestPorts()
	ports.UserGuard = &fakeUserGuard{active: false}
	ports.Bridge = &testBridgePort{}
	runner := newFakeRuntimeRunner()
	ports.Processes = runner
	_, svc := newTestService(t, ports)
	insertActiveRun(t, svc, func(run *agentdto.AgentRun) {
		run.Status = agentdto.RunStatusQueued
		run.LeaseOwner = ""
		run.LeaseExpiresAt = nil
	})
	svc.recoverRun(testRunID)
	waitFor(t, 5*time.Second, func() bool {
		run, found, err := svc.store.GetRun(ctx, testRunID)
		return err == nil && found && run.Status == agentdto.RunStatusCancelled
	}, "disabled account queued run should be cancelled before runtime start")
	if runner.startedCount() != 0 || ports.Bridge.(*testBridgePort).opened != 0 || len(modelStep.snapshot()) != 0 || len(media.requests) != 0 {
		t.Fatalf("executeRun must not start disabled account runtime: started=%d opened=%d model=%d media=%d", runner.startedCount(), ports.Bridge.(*testBridgePort).opened, len(modelStep.snapshot()), len(media.requests))
	}
}

func TestStopAgentRunSessionsCancelsCapturedProcessesAndPublishes(t *testing.T) {
	ctx := context.Background()
	runner := newFakeRuntimeRunner()
	session := newFakeRuntimeSession()
	runner.sessions["run-stop-1"] = session
	broker := NewEventBroker()
	notify, unsubscribe := broker.Subscribe("run-stop-1")
	defer unsubscribe()
	if err := StopAgentRunSessions(ctx, runner, broker, "u1", []string{"run-stop-1"}); err != nil {
		t.Fatalf("StopAgentRunSessions: %v", err)
	}
	if !session.wasCanceled() {
		t.Fatal("captured runtime session should be canceled")
	}
	select {
	case <-notify:
	case <-time.After(time.Second):
		t.Fatal("stop notification should publish run change for SSE")
	}
}

type fakeRemoteCancelRunner struct {
	*fakeRuntimeRunner
	remoteCancelled []string
}

func (f *fakeRemoteCancelRunner) CancelRunRemote(runID string) bool {
	f.remoteCancelled = append(f.remoteCancelled, runID)
	return true
}

func TestStopAgentRunSessionsAndCancelRunUseRemoteCancelWhenNotLocal(t *testing.T) {
	ctx := context.Background()
	runner := &fakeRemoteCancelRunner{fakeRuntimeRunner: newFakeRuntimeRunner()}
	broker := NewEventBroker()

	// 1. 封禁/停用/注销停进程路径：本机无活跃会话时必须回退调用 CancelRunRemote 广播全集群。
	if err := StopAgentRunSessions(ctx, runner, broker, "u1", []string{"run-remote-ban-1"}); err != nil {
		t.Fatalf("StopAgentRunSessions: %v", err)
	}
	if len(runner.remoteCancelled) != 1 || runner.remoteCancelled[0] != "run-remote-ban-1" {
		t.Fatalf("expected CancelRunRemote for remote ban run, got %v", runner.remoteCancelled)
	}

	// 2. Agent 入口快速降级：RunnerHealth 返回 503 时 CreateRun 毫秒级拒绝且不落库。
	ports, _, _, _, _, _ := newTestPorts()
	ports.Processes = runner
	ports.RunnerHealth = func() error {
		return kernel.NewBusinessError(kernel.ReasonUnavailable, "Agent 运行时暂不可用")
	}
	_, svc := newTestService(t, ports)
	_, err := svc.CreateRun(ctx, "u1", agentdto.CreateRunRequest{
		ProjectID:      "p1",
		ConversationID: "c1",
		Prompt:         "hello",
		IdempotencyKey: "idem-degrade-1",
		MaxCredits:     100,
		MaxSteps:       5,
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonUnavailable {
		t.Fatalf("CreateRun with unhealthy runner err = %v, want unavailable", err)
	}
}
