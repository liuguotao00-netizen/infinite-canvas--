package generation

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestRuntimeRunCompletesMultipleBatchesAndCancelsWithoutDeadlock(t *testing.T) {
	runtime := NewRuntime(nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var executed atomic.Int32
	claim := func() func() {
		if executed.Load() >= 32 {
			return nil
		}
		return func() {
			executed.Add(1)
			time.Sleep(time.Millisecond)
		}
	}
	done := make(chan error, 1)
	go func() { done <- runtime.Run(ctx, claim) }()
	deadline := time.Now().Add(3 * time.Second)
	for executed.Load() < 32 && time.Now().Before(deadline) {
		runtime.Wake()
		time.Sleep(5 * time.Millisecond)
	}
	if executed.Load() < 32 {
		cancel()
		t.Fatalf("executed only %d tasks", executed.Load())
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run err=%v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Runtime.Run deadlocked after cancel")
	}
}

// TestRuntimeRunRecoversFromPanicAndReleasesSlots 验证并发任务发生 panic 时不崩溃且安全释放 slot，
// 后续正常任务仍可继续领取执行，关停不死锁。
func TestRuntimeRunRecoversFromPanicAndReleasesSlots(t *testing.T) {
	runtime := NewRuntime(nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var claimed atomic.Int32
	var normalDone atomic.Int32
	panicCount := int32(MaxConcurrentTasks * 2)
	normalTarget := int32(MaxConcurrentTasks * 2)

	claim := func() func() {
		idx := claimed.Add(1)
		if idx <= panicCount {
			return func() { panic("task execution panic") }
		}
		if idx <= panicCount+normalTarget {
			return func() { normalDone.Add(1) }
		}
		return nil
	}

	done := make(chan error, 1)
	go func() { done <- runtime.Run(ctx, claim) }()

	deadline := time.Now().Add(3 * time.Second)
	for normalDone.Load() < normalTarget && time.Now().Before(deadline) {
		runtime.Wake()
		time.Sleep(5 * time.Millisecond)
	}
	if normalDone.Load() != normalTarget {
		cancel()
		t.Fatalf("slots leaked after panics: normalDone=%d want=%d", normalDone.Load(), normalTarget)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Runtime.Run deadlocked after panic recovery")
	}
}
