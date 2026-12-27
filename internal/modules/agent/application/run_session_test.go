package application

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
)

func TestRunSessionLifecycleAndNoLeak(t *testing.T) {
	_, svc := newTestService(t, Ports{})
	for i := range 200 {
		runID := fmt.Sprintf("run-%d", i)
		if !svc.tryStartRunSession(runID) {
			t.Fatalf("expected session %s to start", runID)
		}
		if svc.tryStartRunSession(runID) {
			t.Fatalf("expected duplicate session %s to be rejected", runID)
		}
		if !svc.isRunSessionActive(runID) {
			t.Fatalf("expected session %s to be active", runID)
		}
		_ = svc.readCacheForRun(runID)
		_ = svc.tokenCounterForRun(runID, "r1|m1")
		svc.releaseRunCaches(runID)
		svc.finishRunSession(runID)
		if svc.isRunSessionActive(runID) {
			t.Fatalf("expected session %s to be cleared", runID)
		}
	}
	svc.invalidateReadCache("unknown-run")
	_ = svc.readCacheForRun("unknown-run")
	_ = svc.tokenCounterForRun("unknown-run", "r1|m1")
	svc.sessionsMu.Lock()
	remaining := len(svc.sessions)
	svc.sessionsMu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected no leaked run sessions, got %d", remaining)
	}
}

func TestWithFencedRunTxConcurrentWithoutProcessLock(t *testing.T) {
	_, svc := newTestService(t, Ports{})
	ctx := context.Background()
	now := time.Now().UTC()
	run := &agentdto.AgentRun{
		ID: "run-concurrent", UserID: "u1", ProjectID: "p1", ConversationID: "c1",
		Status: agentdto.RunStatusRunning, IdempotencyKey: "idem-concurrent", RequestHash: "h1",
		ModelSelectionJSON: "{}", StateJSON: "{}", LeaseOwner: "inst-1", LeaseEpoch: 1,
		Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := svc.store.CreateRun(ctx, run); err != nil {
		t.Fatalf("create run: %v", err)
	}
	const workers = 12
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := svc.withFencedRunTx(ctx, run.ID, "inst-1", 1, func(_ *repository.Store, _ *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
				return nil, emit(agentdto.EventMessageDelta, map[string]any{"delta": fmt.Sprintf("d%d", idx)})
			})
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("unexpected concurrent error: %v", err)
	}
	events, err := svc.store.ListEventsAfter(ctx, run.ID, 0, 100)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	if len(events) != workers {
		t.Fatalf("expected %d events, got %d", workers, len(events))
	}
	for i, ev := range events {
		want := int64(i + 1)
		if ev.Sequence != want {
			t.Fatalf("event %d sequence = %d, want %d", i, ev.Sequence, want)
		}
	}
	latest, found, err := svc.store.GetRun(ctx, run.ID)
	if err != nil || !found {
		t.Fatalf("reload run: found=%v err=%v", found, err)
	}
	if latest.Revision != 1+workers {
		t.Fatalf("revision = %d, want %d", latest.Revision, 1+workers)
	}
}
