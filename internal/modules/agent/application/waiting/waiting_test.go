package waiting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

type stubWaitingStore struct {
	mu               sync.Mutex
	waits            map[string]*agentmodel.WaitingCall
	runs             map[string]*agentdto.AgentRun
	cards            map[string]agentdto.ActionCard
	expiredApprovals []string
	cancelledRuns    []string
	deferredTools    []string
}

func newStubWaitingStore() *stubWaitingStore {
	return &stubWaitingStore{
		waits: map[string]*agentmodel.WaitingCall{},
		runs:  map[string]*agentdto.AgentRun{},
		cards: map[string]agentdto.ActionCard{},
	}
}

func (s *stubWaitingStore) Transaction(_ context.Context, fn func(tx Store) error) error {
	return fn(s)
}

func (s *stubWaitingStore) CreateWaitingCall(_ context.Context, w *agentmodel.WaitingCall) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := *w
	s.waits[w.ID] = &copied
	return nil
}

func (s *stubWaitingStore) GetWaitingCallByRunCall(_ context.Context, runID, callID string) (*agentmodel.WaitingCall, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.waits {
		if w.RunID == runID && w.CallID == callID {
			copied := *w
			return &copied, true, nil
		}
	}
	return nil, false, nil
}

func (s *stubWaitingStore) GetWaitingCallByApproval(_ context.Context, approvalID string) (*agentmodel.WaitingCall, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.waits {
		if w.FormID == approvalID {
			copied := *w
			return &copied, true, nil
		}
	}
	return nil, false, nil
}

func (s *stubWaitingStore) ListActiveWaitingCallsForRun(_ context.Context, runID string) ([]agentmodel.WaitingCall, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]agentmodel.WaitingCall, 0)
	for _, w := range s.waits {
		if w.RunID == runID && w.Status == agentdto.WaitingCallStatusWaiting {
			out = append(out, *w)
		}
	}
	return out, nil
}

func (s *stubWaitingStore) ListUnconsumedReadyWaitingCallsForRun(_ context.Context, runID string) ([]agentmodel.WaitingCall, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]agentmodel.WaitingCall, 0)
	for _, w := range s.waits {
		if w.RunID == runID && w.Status == agentdto.WaitingCallStatusReady && w.ConsumedAt == nil {
			out = append(out, *w)
		}
	}
	return out, nil
}

func (s *stubWaitingStore) FinishAction(_ context.Context, attemptID, state, receipt string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, c := range s.cards {
		if c.Attempt.ID == attemptID {
			c.Attempt.State = state
			c.Attempt.Receipt = receipt
			s.cards[k] = c
		}
	}
	return nil
}

func (s *stubWaitingStore) PromoteApprovalWaitingToMediaTx(_ context.Context, id, formID string, formVersion int64, kind, taskID, batchID string, expiresAt, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.waits[id]
	if !ok || w.FormID != formID || w.FormVersion != formVersion || w.Status != agentdto.WaitingCallStatusWaiting || w.Kind != agentdto.WaitingCallKindApproval {
		return false, nil
	}
	w.Kind = kind
	w.TaskID = taskID
	w.BatchID = batchID
	w.ExpiresAt = expiresAt
	w.UpdatedAt = now
	return true, nil
}

func (s *stubWaitingStore) MarkWaitingCallReady(_ context.Context, id, formID string, formVersion int64, resumeJSON string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.waits[id]
	if !ok || w.FormID != formID || w.FormVersion != formVersion || w.Status != agentdto.WaitingCallStatusWaiting {
		return false, nil
	}
	w.Status = agentdto.WaitingCallStatusReady
	w.ResumeJSON = resumeJSON
	w.UpdatedAt = now
	return true, nil
}

func (s *stubWaitingStore) ExpireWaitingCall(_ context.Context, id, formID string, formVersion int64, reason string, dueBefore time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.waits[id]
	if !ok || w.FormID != formID || w.FormVersion != formVersion || w.Status != agentdto.WaitingCallStatusWaiting || w.ExpiresAt.After(dueBefore) {
		return false, nil
	}
	w.Status = agentdto.WaitingCallStatusExpired
	w.CloseReason = reason
	w.UpdatedAt = dueBefore
	return true, nil
}

func (s *stubWaitingStore) ExpiredWaitingCalls(_ context.Context, now, afterExpiresAt time.Time, afterID string, limit int) ([]agentmodel.WaitingCall, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]agentmodel.WaitingCall, 0)
	for _, w := range s.waits {
		if w.Status != agentdto.WaitingCallStatusWaiting || w.ExpiresAt.After(now) {
			continue
		}
		if !afterExpiresAt.IsZero() && (w.ExpiresAt.Before(afterExpiresAt) || (w.ExpiresAt.Equal(afterExpiresAt) && w.ID <= afterID)) {
			continue
		}
		out = append(out, *w)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (s *stubWaitingStore) ActionCards(_ context.Context, _, _, _, approvalID string) ([]agentdto.ActionCard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	card, ok := s.cards[approvalID]
	if !ok {
		return nil, nil
	}
	return []agentdto.ActionCard{card}, nil
}

func (s *stubWaitingStore) ExpirePendingApprovalTx(_ context.Context, approvalID, intentID, reason string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	card, ok := s.cards[approvalID]
	if !ok || card.Intent.ID != intentID || card.Approval.State != "pending" {
		return false, nil
	}
	card.Approval.State = "expired"
	card.Approval.Actor = "system"
	card.Approval.Reason = reason
	card.Approval.DecidedAt = &now
	card.Attempt.State = agentdto.AttemptStateClosed
	s.cards[approvalID] = card
	s.expiredApprovals = append(s.expiredApprovals, approvalID)
	return true, nil
}

func (s *stubWaitingStore) LockRunForEvents(_ context.Context, _ string) error { return nil }

func (s *stubWaitingStore) GetRun(_ context.Context, runID string) (*agentdto.AgentRun, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.runs[runID]
	if !ok {
		return nil, false, nil
	}
	copied := *run
	return &copied, true, nil
}

func (s *stubWaitingStore) CancelRunOnWaitingExpiredTx(_ context.Context, runID string, w *agentmodel.WaitingCall, _, _, _ string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run, ok := s.runs[runID]; ok {
		run.Status = agentdto.RunStatusCancelled
		run.WaitingCallID = ""
		run.CompletedAt = &now
		s.cancelledRuns = append(s.cancelledRuns, runID)
	}
	s.deferredTools = append(s.deferredTools, w.CallID)
	return true, nil
}

func (s *stubWaitingStore) ProjectWaitingDeferredTx(_ context.Context, _ string, w *agentmodel.WaitingCall, _, _ string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deferredTools = append(s.deferredTools, w.CallID)
	return nil
}

func TestRunStatusForWaitingAndPromoteMediaWait(t *testing.T) {
	cases := []struct {
		kind string
		want string
	}{
		{agentdto.WaitingCallKindForm, agentdto.RunStatusWaitingInput},
		{agentdto.WaitingCallKindApproval, agentdto.RunStatusWaitingApproval},
		{agentdto.WaitingCallKindMedia, agentdto.RunStatusWaitingMedia},
		{agentdto.WaitingCallKindMediaBatch, agentdto.RunStatusWaitingMedia},
	}
	for _, tc := range cases {
		got := RunStatusForWaiting(&agentmodel.WaitingCall{Kind: tc.kind})
		if got != tc.want {
			t.Fatalf("kind=%s want=%s got=%s", tc.kind, tc.want, got)
		}
	}

	store := newStubWaitingStore()
	engine := NewEngine(EngineDeps{Store: store, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	ctx := context.Background()
	now := time.Now().UTC()

	// 直接登记 media_batch 等待并验证幂等性。
	w1, err := engine.RegisterMediaWaitTx(ctx, store, RegisterMediaWaitInput{
		UserID: "u1", ProjectID: "p1", ConversationID: "c1", Runtime: "api",
		Kind: agentdto.WaitingCallKindMediaBatch, RunID: "run-1", CallID: "call-1",
		ToolName: "generate_media_batch", BatchID: "batch-1", Now: now,
	})
	if err != nil || w1.Kind != agentdto.WaitingCallKindMediaBatch || w1.BatchID != "batch-1" {
		t.Fatalf("RegisterMediaWaitTx failed: %+v err=%v", w1, err)
	}
	w1Dup, err := engine.RegisterMediaWaitTx(ctx, store, RegisterMediaWaitInput{
		Kind: agentdto.WaitingCallKindMediaBatch, RunID: "run-1", CallID: "call-1", BatchID: "batch-1",
	})
	if err != nil || w1Dup.ID != w1.ID {
		t.Fatalf("RegisterMediaWaitTx should be idempotent: %+v vs %+v", w1, w1Dup)
	}

	// approval 晋升为 media。
	store.waits["w-apv"] = &agentmodel.WaitingCall{
		ID: "w-apv", Runtime: "api", Kind: agentdto.WaitingCallKindApproval, RunID: "run-2", CallID: "call-2",
		FormID: "apv-2", FormVersion: 1, Status: agentdto.WaitingCallStatusWaiting, ExpiresAt: now.Add(time.Minute),
	}
	promoted, ok, err := engine.PromoteApprovalToMediaWaitTx(ctx, store, "apv-2", agentdto.WaitingCallKindMedia, "task-99", "", now.Add(10*time.Minute), now)
	if err != nil || !ok || promoted.Kind != agentdto.WaitingCallKindMedia || promoted.TaskID != "task-99" {
		t.Fatalf("PromoteApprovalToMediaWaitTx failed: ok=%v promoted=%+v err=%v", ok, promoted, err)
	}
}

func TestDeliveryApprovalOutcomeNeverMasksInProgressAsExecuted(t *testing.T) {
	inProgressCard := &agentdto.ActionCard{
		Attempt: agentdto.ExecutionAttempt{
			State:   agentdto.AttemptStateRunning,
			Receipt: `{"inProgress":true,"taskId":"task-1"}`,
		},
	}
	executed, outcome, delivery := DeliveryApprovalOutcome(inProgressCard)
	if executed || outcome != agentdto.AttemptStateRunning || delivery["taskId"] != "task-1" {
		t.Fatalf("inProgress must never be marked executed=true: executed=%v outcome=%s delivery=%+v", executed, outcome, delivery)
	}

	doneCard := &agentdto.ActionCard{
		Attempt: agentdto.ExecutionAttempt{
			State:   agentdto.AttemptStateCompleted,
			Receipt: `{"ok":true,"taskId":"task-1"}`,
		},
	}
	executed, outcome, _ = DeliveryApprovalOutcome(doneCard)
	if !executed || outcome != agentdto.AttemptStateCompleted {
		t.Fatalf("completed card should return executed=true: executed=%v outcome=%s", executed, outcome)
	}
}

func TestExpireDueWaitingCallsCancelsRunWithoutTouchingApproved(t *testing.T) {
	store := newStubWaitingStore()
	now := time.Now().UTC()
	past := now.Add(-time.Minute)

	// 1. 过期 pending 审批 -> actor="system" 置 expired，Run 取消。
	store.waits["w-pending"] = &agentmodel.WaitingCall{
		ID: "w-pending", UserID: "u1", ProjectID: "p1", ConversationID: "c1", Runtime: "api",
		Kind: agentdto.WaitingCallKindApproval, RunID: "run-1", CallID: "call-1",
		FormID: "apv-1", FormVersion: 1, Status: agentdto.WaitingCallStatusWaiting, ExpiresAt: past,
	}
	store.runs["run-1"] = &agentdto.AgentRun{
		ID: "run-1", UserID: "u1", Status: agentdto.RunStatusWaitingApproval, WaitingCallID: "w-pending",
	}
	store.cards["apv-1"] = agentdto.ActionCard{
		Intent:   agentdto.ActionIntent{ID: "int-1"},
		Approval: agentdto.Approval{ID: "apv-1", IntentID: "int-1", State: "pending"},
		Attempt:  agentdto.ExecutionAttempt{ID: "att-1", IntentID: "int-1", State: agentdto.AttemptStateWaiting},
	}

	// 2. 已批准审批即使过期也不得被过期扫描误关。
	store.waits["w-approved"] = &agentmodel.WaitingCall{
		ID: "w-approved", UserID: "u1", ProjectID: "p1", ConversationID: "c1", Runtime: "api",
		Kind: agentdto.WaitingCallKindApproval, RunID: "run-2", CallID: "call-2",
		FormID: "apv-2", FormVersion: 1, Status: agentdto.WaitingCallStatusWaiting, ExpiresAt: past,
	}
	store.runs["run-2"] = &agentdto.AgentRun{
		ID: "run-2", UserID: "u1", Status: agentdto.RunStatusWaitingApproval, WaitingCallID: "w-approved",
	}
	store.cards["apv-2"] = agentdto.ActionCard{
		Intent:   agentdto.ActionIntent{ID: "int-2"},
		Approval: agentdto.Approval{ID: "apv-2", IntentID: "int-2", State: "approved"},
	}

	var published []string
	engine := NewEngine(EngineDeps{
		Store:  store,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Hooks: RunLifecycleHooks{
			OnPublishRun: func(runID string) {
				published = append(published, runID)
			},
		},
	})
	engine.ExpireDueWaitingCalls(context.Background(), now)

	if store.cards["apv-1"].Approval.State != "expired" || store.cards["apv-1"].Approval.Actor != "system" {
		t.Fatalf("pending approval should be expired by system: %+v", store.cards["apv-1"].Approval)
	}
	if store.runs["run-1"].Status != agentdto.RunStatusCancelled {
		t.Fatalf("run-1 should be cancelled, got %s", store.runs["run-1"].Status)
	}
	if store.waits["w-approved"].Status != agentdto.WaitingCallStatusWaiting || store.runs["run-2"].Status != agentdto.RunStatusWaitingApproval {
		t.Fatalf("approved waiting must not be expired: wait=%+v run=%+v", store.waits["w-approved"], store.runs["run-2"])
	}
	if len(published) != 1 || published[0] != "run-1" {
		t.Fatalf("unexpected published runs: %+v", published)
	}
}

func TestMediaWaiterPoolZeroPollingNotifyDedupAndClose(t *testing.T) {
	var observeCount atomic.Int32
	doneCh := make(chan string, 2)
	pool := NewMediaWaiterPool(func(_ context.Context, card agentdto.ActionCard, taskID string) (bool, error) {
		n := observeCount.Add(1)
		if n >= 2 {
			doneCh <- card.Intent.ID + ":" + taskID
			return true, nil
		}
		return false, nil
	}, MediaWaiterOptions{
		FastInterval: 10 * time.Second,
		SlowInterval: 20 * time.Second,
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	defer pool.Close()

	card := agentdto.ActionCard{Intent: agentdto.ActionIntent{ID: "intent-1", RunID: "run-cancelled"}}
	if !pool.Watch(card, "task-100") {
		t.Fatal("Watch should succeed")
	}
	// 同 intentID 去重，ActiveCount 仍为 1。
	if !pool.Watch(card, "task-100") || pool.ActiveCount() != 1 {
		t.Fatalf("Watch must deduplicate by intentID, active=%d", pool.ActiveCount())
	}

	// 通过 NotifyTaskDone O(1) 非阻塞唤醒，无需等待 10s 兜底定时器。
	if !pool.NotifyTaskDone("task-100") {
		t.Fatal("NotifyTaskDone should locate task-100")
	}
	// 稍等第一次观察完成，再发第二次唤醒使其收敛。
	time.Sleep(25 * time.Millisecond)
	pool.NotifyTaskDone("task-100")

	select {
	case got := <-doneCh:
		if got != "intent-1:task-100" {
			t.Fatalf("unexpected done signal: %s", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for zero-polling NotifyTaskDone")
	}

	// 等待清理完成。
	deadline := time.Now().Add(time.Second)
	for pool.ActiveCount() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if pool.ActiveCount() != 0 {
		t.Fatalf("expected active count 0 after completion, got %d", pool.ActiveCount())
	}
}

func TestBuildResumeEnvelopePureDTO(t *testing.T) {
	payload := agentdto.WorkResumePayload{
		WaitingCallID: "w-1", CallID: "call-1", Tool: "generate_image", Kind: agentdto.WaitingCallKindMedia,
		FormID: "apv-1", FormVersion: 2, WorkVersion: 3,
	}
	raw, _ := json.Marshal(payload)
	w := &agentmodel.WaitingCall{
		ID: "w-1", Kind: agentdto.WaitingCallKindMedia, FormID: "apv-1", FormVersion: 2,
		TaskID: "task-1", ResumeJSON: string(raw),
	}
	env, err := BuildResumeEnvelope(w, 5)
	if err != nil || env == nil {
		t.Fatalf("BuildResumeEnvelope failed: %+v err=%v", env, err)
	}
	if env.CallID != "call-1" || env.CustomType != "waiting_call_result" || !strings.Contains(env.Content, "w-1:apv-1:2") {
		t.Fatalf("unexpected envelope: %+v", env)
	}
	if env.Details["resumeEpoch"] != int64(5) || env.Details["taskId"] != "task-1" || env.Details["kind"] != agentdto.WaitingCallKindMedia {
		t.Fatalf("unexpected envelope details: %+v", env.Details)
	}
}

func TestMediaWaiterPoolImmediateCheckAndPermanentErrorExit(t *testing.T) {
	t.Run("Watch triggers immediate first check without waiting 15s fallback", func(t *testing.T) {
		var checks atomic.Int32
		doneCh := make(chan string, 1)
		pool := NewMediaWaiterPool(func(_ context.Context, card agentdto.ActionCard, taskID string) (bool, error) {
			checks.Add(1)
			doneCh <- card.Intent.ID + ":" + taskID
			return true, nil
		}, MediaWaiterOptions{
			FastInterval: 15 * time.Second,
			SlowInterval: 30 * time.Second,
			Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		})
		defer pool.Close()

		start := time.Now()
		if !pool.Watch(agentdto.ActionCard{Intent: agentdto.ActionIntent{ID: "int-fast"}}, "task-fast") {
			t.Fatal("Watch should succeed")
		}
		select {
		case got := <-doneCh:
			if got != "int-fast:task-fast" {
				t.Fatalf("unexpected done signal: %s", got)
			}
			if elapsed := time.Since(start); elapsed > time.Second {
				t.Fatalf("Watch must trigger immediate first check, took %v", elapsed)
			}
		case <-time.After(time.Second):
			t.Fatal("Watch failed to trigger immediate check within 1s (15s blind spot regression)")
		}
		deadline := time.Now().Add(time.Second)
		for pool.ActiveCount() > 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if pool.ActiveCount() != 0 {
			t.Fatalf("expected ActiveCount=0, got %d", pool.ActiveCount())
		}
	})

	t.Run("permanent observe error converges and exits without goroutine leak", func(t *testing.T) {
		var failedTask atomic.Value
		permDone := make(chan struct{}, 1)
		pool := NewMediaWaiterPool(func(_ context.Context, _ agentdto.ActionCard, _ string) (bool, error) {
			return false, fmt.Errorf("%w: task 404 not found", ErrPermanentObserveError)
		}, MediaWaiterOptions{
			FastInterval: 10 * time.Second,
			Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
			OnPermanentFailure: func(_ context.Context, card agentdto.ActionCard, taskID string, err error) {
				if errors.Is(err, ErrPermanentObserveError) {
					failedTask.Store(card.Intent.ID + ":" + taskID)
					permDone <- struct{}{}
				}
			},
		})
		defer pool.Close()

		pool.Watch(agentdto.ActionCard{Intent: agentdto.ActionIntent{ID: "int-404"}}, "task-404")
		select {
		case <-permDone:
		case <-time.After(time.Second):
			t.Fatal("expected OnPermanentFailure callback for ErrPermanentObserveError")
		}
		if got, _ := failedTask.Load().(string); got != "int-404:task-404" {
			t.Fatalf("unexpected failed task: %q", got)
		}
		deadline := time.Now().Add(time.Second)
		for pool.ActiveCount() > 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if pool.ActiveCount() != 0 {
			t.Fatalf("permanent error watcher leaked: active=%d", pool.ActiveCount())
		}
	})

	t.Run("consecutive transient errors hit threshold and exit cleanly", func(t *testing.T) {
		var attempts atomic.Int32
		permDone := make(chan struct{}, 1)
		pool := NewMediaWaiterPool(func(_ context.Context, _ agentdto.ActionCard, _ string) (bool, error) {
			attempts.Add(1)
			return false, errors.New("db timeout")
		}, MediaWaiterOptions{
			FastInterval:         10 * time.Millisecond,
			SlowInterval:         10 * time.Millisecond,
			MaxConsecutiveErrors: 3,
			Logger:               slog.New(slog.NewTextHandler(io.Discard, nil)),
			OnPermanentFailure: func(_ context.Context, _ agentdto.ActionCard, _ string, _ error) {
				permDone <- struct{}{}
			},
		})
		defer pool.Close()

		pool.Watch(agentdto.ActionCard{Intent: agentdto.ActionIntent{ID: "int-err3"}}, "task-err3")
		select {
		case <-permDone:
		case <-time.After(time.Second):
			t.Fatal("expected watcher to exit after MaxConsecutiveErrors=3")
		}
		if attempts.Load() != 3 {
			t.Fatalf("expected exactly 3 attempts before exit, got %d", attempts.Load())
		}
		deadline := time.Now().Add(time.Second)
		for pool.ActiveCount() > 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if pool.ActiveCount() != 0 {
			t.Fatalf("consecutive error watcher leaked: active=%d", pool.ActiveCount())
		}
	})
}

func TestWaitingExpiryInvokesRunExpiredHook(t *testing.T) {
	store := newStubWaitingStore()
	now := time.Now().UTC()
	store.waits["w-batch"] = &agentmodel.WaitingCall{
		ID: "w-batch", UserID: "u1", ProjectID: "p1", ConversationID: "c1", Runtime: "api",
		Kind: agentdto.WaitingCallKindMediaBatch, RunID: "run-batch-exp", CallID: "call-batch",
		FormID: "batch-mb-exp", FormVersion: 1, BatchID: "mb-exp",
		Status: agentdto.WaitingCallStatusWaiting, ExpiresAt: now.Add(-time.Second),
	}
	store.runs["run-batch-exp"] = &agentdto.AgentRun{
		ID: "run-batch-exp", UserID: "u1", Status: agentdto.RunStatusWaitingMedia, WaitingCallID: "w-batch",
	}
	var expiredRuns []string
	engine := NewEngine(EngineDeps{
		Store:  store,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Hooks: RunLifecycleHooks{
			OnRunExpired: func(_ context.Context, runID string, _ *agentmodel.WaitingCall) {
				expiredRuns = append(expiredRuns, runID)
			},
		},
	})
	engine.ExpireDueWaitingCalls(context.Background(), now)
	if len(expiredRuns) != 1 || expiredRuns[0] != "run-batch-exp" {
		t.Fatalf("expected OnRunExpired hook for run-batch-exp, got %+v", expiredRuns)
	}
}

func TestDecideRunWakeUpTxBarrier(t *testing.T) {
	store := newStubWaitingStore()
	now := time.Now().UTC()
	engine := NewEngine(EngineDeps{Store: store, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	ctx := context.Background()

	// 同 Run 存在 1 条 ready + 1 条仍在 waiting：绝不早醒，推进指针到队首活跃等待。
	store.waits["w-done"] = &agentmodel.WaitingCall{
		ID: "w-done", RunID: "run-b", Kind: agentdto.WaitingCallKindMedia,
		Status: agentdto.WaitingCallStatusReady, CreatedAt: now, UpdatedAt: now,
	}
	store.waits["w-active"] = &agentmodel.WaitingCall{
		ID: "w-active", RunID: "run-b", Kind: agentdto.WaitingCallKindMedia, TaskID: "task-2",
		Status: agentdto.WaitingCallStatusWaiting, CreatedAt: now.Add(time.Second), UpdatedAt: now,
	}
	dec, err := engine.DecideRunWakeUpTx(ctx, store, "run-b", agentdto.RunStatusWaitingMedia, "w-done")
	if err != nil {
		t.Fatalf("DecideRunWakeUpTx err: %v", err)
	}
	if dec.ShouldWake || dec.NextWaitingID != "w-active" || dec.NextActiveTask != "task-2" || dec.ClearActiveList {
		t.Fatalf("expected barrier hold while active waiting exists, got %+v", dec)
	}

	// 兄弟等待也变为 ready：屏障解除，唤醒转 queued 并清空 ActiveTaskIDs。
	store.waits["w-active"].Status = agentdto.WaitingCallStatusReady
	dec2, err := engine.DecideRunWakeUpTx(ctx, store, "run-b", agentdto.RunStatusWaitingMedia, "w-active")
	if err != nil {
		t.Fatalf("DecideRunWakeUpTx err: %v", err)
	}
	if !dec2.ShouldWake || dec2.NextRunStatus != agentdto.RunStatusQueued || !dec2.ClearActiveList || dec2.NextWaitingID == "" {
		t.Fatalf("expected wake when all waitings ready, got %+v", dec2)
	}
}
