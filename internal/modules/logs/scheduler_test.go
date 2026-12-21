package logs

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestSchedulerLifecycle(t *testing.T) {
	ready := make(chan struct{}, 1)
	load := func() (string, int, error) {
		select {
		case ready <- struct{}{}:
		default:
		}
		return "0 3 * * *", 14, nil
	}
	a, b := NewCleanup(load, func(context.Context, int) (int, error) { return 0, nil }), NewCleanup(load, func(context.Context, int) (int, error) { return 0, nil })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("未启动")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); a.Refresh(); b.Refresh() }()
	}
	wg.Wait()
	if len(a.cron.Entries()) != 1 || b.cron != nil {
		t.Fatal("定时计划未隔离")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil || a.cron != nil {
			t.Fatal("未关闭")
		}
	case <-time.After(time.Second):
		t.Fatal("关停超时")
	}
	a.Refresh()
}

// TestCleanupSchedulerCancelsSlowJobAndStopsWithTimeout 验证 cron 回调接收取消 ctx 并能尽快退出，
// 且不响应取消的慢任务不会无限阻塞关停。
func TestCleanupSchedulerCancelsSlowJobAndStopsWithTimeout(t *testing.T) {
	jobStarted := make(chan struct{})
	var once sync.Once
	cleanup := NewCleanup(
		func() (string, int, error) { return "@every 10ms", 7, nil },
		func(ctx context.Context, days int) (int, error) {
			once.Do(func() { close(jobStarted) })
			<-ctx.Done()
			return 0, ctx.Err()
		},
	)
	cleanup.stopTimeout = 200 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- cleanup.Run(ctx) }()
	select {
	case <-jobStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("cron job did not start")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run blocked after cancel")
	}

	release := make(chan struct{})
	stuck := NewCleanup(
		func() (string, int, error) { return "@every 10ms", 7, nil },
		func(ctx context.Context, days int) (int, error) {
			<-release
			return 0, nil
		},
	)
	stuck.stopTimeout = 50 * time.Millisecond
	ctx2, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan error, 1)
	go func() { done2 <- stuck.Run(ctx2) }()
	time.Sleep(100 * time.Millisecond)
	cancel2()
	select {
	case err := <-done2:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("stuck scheduler job must not block Run beyond stopTimeout")
	}
	close(release)
}
