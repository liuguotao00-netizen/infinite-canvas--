package channels

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"mfncanvas/internal/platform/config"
	platformredis "mfncanvas/internal/platform/redis"
)

func TestCatalogConcurrentInvalidation(t *testing.T) {
	var a, b Catalog[int]
	v, w := 1, 2
	load := func() (*int, error) { return &v, nil }
	_, _ = a.Get(load)
	_, _ = b.Get(load)
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() { defer wg.Done(); a.Invalidate(); _, _ = a.Get(load) }()
	}
	wg.Wait()
	a.Invalidate()
	next := func() (*int, error) { return &w, nil }
	x, _ := a.Get(next)
	y, _ := b.Get(next)
	if x != &w || y != &v {
		t.Fatal("目录跨实例失效")
	}
	// 模拟快照超过 TTL 但仍在 maxStale 窗口内。
	cur := a.state.Load()
	a.state.Store(&catalogState[int]{
		snapshot: cur.snapshot,
		loadedAt: time.Now().Add(-time.Minute),
		gen:      cur.gen,
	})
	failed := func() (*int, error) { return nil, errors.New("offline") }
	if x, err := a.Get(failed); err != nil || x != &w {
		t.Fatal("未使用旧快照")
	}
	if x, _ := a.Get(load); x != &w {
		t.Fatal("退避期重复刷新")
	}
	a.Invalidate()
	if x, _ := a.Get(load); x != &v {
		t.Fatal("失效未清除退避")
	}
}

func TestCatalogSingleflightDeduplicatesConcurrentLoads(t *testing.T) {
	var catalog Catalog[int]
	var loads atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	value := 42
	load := func() (*int, error) {
		if loads.Add(1) == 1 {
			close(started)
			<-release
		}
		return &value, nil
	}

	var wg sync.WaitGroup
	results := make([]*int, 16)
	for i := range results {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			got, err := catalog.Get(load)
			if err != nil {
				t.Errorf("Get error: %v", err)
			}
			results[idx] = got
		}(i)
	}
	<-started
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()

	if loads.Load() != 1 {
		t.Fatalf("concurrent loads = %d, want 1", loads.Load())
	}
	for i, got := range results {
		if got != &value {
			t.Fatalf("result[%d] = %v, want %v", i, got, &value)
		}
	}
}

func TestCatalogRedisPubSubInvalidatesPeerInstance(t *testing.T) {
	server := miniredis.RunT(t)
	prevAddr, prevPrefix := config.Cfg.RedisAddr, config.Cfg.RedisPrefix
	config.Cfg.RedisAddr, config.Cfg.RedisPrefix = server.Addr(), "test-chan-pubsub"
	t.Cleanup(func() {
		config.Cfg.RedisAddr, config.Cfg.RedisPrefix = prevAddr, prevPrefix
	})
	manager := platformredis.NewManager()
	t.Cleanup(func() { _ = manager.Close() })

	var nodeA, nodeB Catalog[int]
	nodeA.AttachRedis(manager, "node-a", nil)
	nodeB.AttachRedis(manager, "node-b", nil)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- nodeB.RunInvalidationListener(ctx)
	}()

	v1, v2 := 1, 2
	if got, err := nodeB.Get(func() (*int, error) { return &v1, nil }); err != nil || got != &v1 {
		t.Fatalf("initial nodeB Get = %v err=%v", got, err)
	}

	// 等待订阅生效后由 nodeA 触发跨实例失效广播。
	deadline := time.Now().Add(2 * time.Second)
	invalidated := false
	for time.Now().Before(deadline) {
		nodeA.Invalidate()
		time.Sleep(30 * time.Millisecond)
		if nodeB.state.Load() == nil {
			invalidated = true
			break
		}
	}
	if !invalidated {
		t.Fatal("nodeB catalog was not invalidated by nodeA Redis Pub/Sub broadcast")
	}
	if got, err := nodeB.Get(func() (*int, error) { return &v2, nil }); err != nil || got != &v2 {
		t.Fatalf("nodeB Get after invalidation = %v err=%v, want v2", got, err)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("invalidation listener did not stop after cancel")
	}
}

func TestHealthIsolationAndSingleflight(t *testing.T) {
	var a, b Health
	now := time.Now().UTC()
	load := func(from, to time.Time) ([]HealthAggregate, error) {
		return []HealthAggregate{{
			ChannelID:     "test",
			Model:         "a",
			Requests24h:   1,
			Succeeded24h:  1,
			Requests7d:    1,
			Succeeded7d:   1,
			RecentResults: []bool{true},
			LastCalledAt:  &now,
		}}, nil
	}
	x, _ := a.ReportFromAggregates(now, load)
	y, _ := b.ReportFromAggregates(now, load)
	z, _ := a.ReportFromAggregates(now, load)
	if x == y || x != z || len(x.Items) != 1 || x.Items[0].Succeeded24h != 1 {
		t.Fatal("健康报告缓存异常")
	}

	var c Health
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.ReportFromAggregates(now, func(from, to time.Time) ([]HealthAggregate, error) {
				if calls.Add(1) == 1 {
					close(started)
					<-release
				}
				return []HealthAggregate{{
					ChannelID:     "c1",
					Model:         "m1",
					Requests24h:   1,
					Succeeded24h:  1,
					Requests7d:    1,
					Succeeded7d:   1,
					RecentResults: []bool{true},
					LastCalledAt:  &now,
				}}, nil
			})
			if err != nil {
				t.Errorf("ReportFromAggregates err: %v", err)
			}
		}()
	}
	<-started
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("concurrent health loads = %d, want 1", calls.Load())
	}
}
