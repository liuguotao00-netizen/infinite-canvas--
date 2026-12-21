package workflows

import (
	"context"
	"testing"
	"time"
)

func TestWakeAndShutdown(t *testing.T) {
	a, b := NewPoller(), NewPoller()
	a.Wake()
	a.Wake()
	if len(a.wake) != 1 || len(b.wake) != 0 {
		t.Fatal("唤醒未隔离或合并")
	}
	for _, p := range []*Poller{a, b} {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			done <- p.Run(ctx, func(string) (bool, error) { return true, nil }, func(time.Time, time.Time) error { cancel(); return nil })
		}()
		if p == b {
			cancel()
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			cancel()
			t.Fatal("轮询未退出")
		}
		cancel()
	}
}
