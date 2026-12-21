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
