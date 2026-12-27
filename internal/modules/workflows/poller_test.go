package workflows

import (
	"context"
	"sync/atomic"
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

// HIGH-29：冷启动未收到本机 Wake 信号时，Run 必须立即执行首次超时扫描，防止重启后历史超时任务永不收敛。
func TestPollerScansImmediatelyOnStartupWithoutWake(t *testing.T) {
	p := NewPoller()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	scanned := make(chan struct{}, 1)
	var cleanupCount atomic.Int32
	done := make(chan error, 1)
	go func() {
		done <- p.Run(ctx,
			func(string) (bool, error) {
				select {
				case scanned <- struct{}{}:
				default:
				}
				return false, nil
			},
			func(time.Time, time.Time) error {
				cleanupCount.Add(1)
				return nil
			},
		)
	}()

	select {
	case <-scanned:
	case <-time.After(500 * time.Millisecond):
		cancel()
		t.Fatal("Poller 启动后未立即执行首次扫描")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Poller Run err=%v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Poller 未随 ctx 取消退出")
	}
	if cleanupCount.Load() < 1 {
		t.Fatalf("cleanupCount = %d, want >= 1", cleanupCount.Load())
	}
}

// HIGH-29：空闲休眠期间即使没有本机 Wake 信号，保底 ticker 仍周期触发扫描（默认 30s）。
func TestPollerFallbackTickerScansPeriodicallyWithoutWake(t *testing.T) {
	if defaultInterval := NewPoller().fallbackScanInterval(); defaultInterval != 30*time.Second {
		t.Fatalf("default fallbackScanInterval = %s, want 30s", defaultInterval)
	}
	p := &Poller{
		wake:             make(chan struct{}, 1),
		pollInterval:     10 * time.Millisecond,
		fallbackInterval: 25 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var scans atomic.Int32
	done := make(chan error, 1)
	go func() {
		done <- p.Run(ctx,
			func(string) (bool, error) {
				if scans.Add(1) >= 3 {
					cancel()
				}
				return false, nil
			},
			func(time.Time, time.Time) error { return nil },
		)
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Poller Run err=%v", err)
		}
	case <-time.After(time.Second):
		cancel()
		t.Fatalf("保底 ticker 未触发周期扫描，scans=%d", scans.Load())
	}
	if scans.Load() < 3 {
		t.Fatalf("scans = %d, want >= 3", scans.Load())
	}
}
