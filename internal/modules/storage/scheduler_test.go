package storage

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestSchedulerLifecycle(t *testing.T) {
	ready := make(chan struct{}, 1)
	load := func() (string, error) {
		select {
		case ready <- struct{}{}:
		default:
		}
		return "0 3 * * *", nil
	}
	a, b := NewCapacity(load, func(context.Context) {}), NewCapacity(load, func(context.Context) {})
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

func TestCapacitySchedulerSlowJobReceivesContextCancel(t *testing.T) {
	jobStarted := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	capacity := NewCapacity(
		func() (string, error) { return "@every 10ms", nil },
		func(ctx context.Context) {
			once.Do(func() { close(jobStarted) })
			select {
			case <-ctx.Done():
			case <-release:
			}
		},
	)
	capacity.stopTimeout = 200 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- capacity.Run(ctx) }()
	select {
	case <-jobStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("capacity job did not start")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("capacity Run blocked after cancel")
	}
	close(release)
}
