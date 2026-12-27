package sms

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"mfncanvas/internal/platform/observability"
	platformredis "mfncanvas/internal/platform/redis"
)

func TestSMSRunWorkerStopsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan error, 1)
	go func() {
		done <- RunWorker(nil, platformredis.NewManager(), nil, ctx)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunWorker error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("sms worker did not stop after context cancel")
	}
}

func TestSMSWorkerLoopRecoversFromPanicAndRestartsUntilCancel(t *testing.T) {
	metrics := observability.NewMetrics()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var attempts atomic.Int32
	restarted := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		runSMSWorkerLoop(ctx, 10*time.Millisecond, func() {
			if attempts.Add(1) == 1 {
				panic("sms worker panic")
			}
			close(restarted)
			<-ctx.Done()
		})
	}()

	select {
	case <-restarted:
	case <-time.After(time.Second):
		t.Fatalf("sms worker loop did not restart after panic, attempts=%d", attempts.Load())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("sms worker loop did not stop after cancel")
	}
	if got := metrics.SampleValue("mfncanvas_goroutine_panics_total", map[string]string{"component": "sms_worker"}); got != 1 {
		t.Fatalf("mfncanvas_goroutine_panics_total{sms_worker} = %v, want 1", got)
	}
}

// TestSMSRetryScannerAtomicClaimPreventsDuplicateAcrossInstances 验证多实例并发扫描重试集合时，
// Redis Lua 原子抢占确保每条到期短信有且仅有 1 个实例消费，且未到期任务保持在队列中。
func TestSMSRetryScannerAtomicClaimPreventsDuplicateAcrossInstances(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })

	key := "test:sms:queue:retry"
	nowUnix := time.Now().Unix()
	const dueCount = 50
	const futureCount = 5

	ctx := context.Background()
	for i := 0; i < dueCount; i++ {
		raw, _ := json.Marshal(QueuePayload{
			RequestID: fmt.Sprintf("due-%02d", i),
			Phone:     "13800138000",
			Code:      "123456",
			Scene:     "login",
		})
		if err := client.ZAdd(ctx, key, redis.Z{Score: float64(nowUnix - 5 + int64(i%5)), Member: string(raw)}).Err(); err != nil {
			t.Fatalf("ZAdd due-%d failed: %v", i, err)
		}
	}
	for i := 0; i < futureCount; i++ {
		raw, _ := json.Marshal(QueuePayload{
			RequestID: fmt.Sprintf("future-%02d", i),
			Phone:     "13800138000",
			Code:      "654321",
			Scene:     "login",
		})
		if err := client.ZAdd(ctx, key, redis.Z{Score: float64(nowUnix + 60 + int64(i)), Member: string(raw)}).Err(); err != nil {
			t.Fatalf("ZAdd future-%d failed: %v", i, err)
		}
	}

	var mu sync.Mutex
	consumed := map[string]int{}
	const workers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			<-start
			err := scanDueRetriesOnce(ctx, client, key, nowUnix, 10, func(_ context.Context, payload QueuePayload) {
				mu.Lock()
				consumed[payload.RequestID]++
				mu.Unlock()
			})
			if err != nil {
				t.Errorf("scanDueRetriesOnce failed: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()

	if len(consumed) != dueCount {
		t.Fatalf("consumed unique items = %d, want %d", len(consumed), dueCount)
	}
	for i := 0; i < dueCount; i++ {
		id := fmt.Sprintf("due-%02d", i)
		if got := consumed[id]; got != 1 {
			t.Fatalf("item %s consumed %d times, want exactly 1", id, got)
		}
	}
	for i := 0; i < futureCount; i++ {
		id := fmt.Sprintf("future-%02d", i)
		if got := consumed[id]; got != 0 {
			t.Fatalf("future item %s should not be consumed, got %d", id, got)
		}
	}
	remaining, err := client.ZCard(ctx, key).Result()
	if err != nil {
		t.Fatalf("ZCard failed: %v", err)
	}
	if remaining != futureCount {
		t.Fatalf("remaining zset count = %d, want %d", remaining, futureCount)
	}
}

// TestSMSRetryScannerRequeuesUnprocessedOnContextCancel 验证批次原子取出后若中途收到 ctx 取消，
// 尚未处理的剩余任务会立即写回 retry zset 而不会丢失，重启或存活实例扫描时可继续精准消费。
func TestSMSRetryScannerRequeuesUnprocessedOnContextCancel(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })

	key := "test:sms:queue:retry:requeue"
	nowUnix := time.Now().Unix()
	for i := 0; i < 5; i++ {
		raw, _ := json.Marshal(QueuePayload{
			RequestID: fmt.Sprintf("req-%d", i),
			Phone:     "13800138000",
			Code:      "999999",
			Scene:     "login",
		})
		if err := client.ZAdd(context.Background(), key, redis.Z{Score: float64(nowUnix - 10 + int64(i)), Member: string(raw)}).Err(); err != nil {
			t.Fatalf("ZAdd req-%d failed: %v", i, err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	var firstPass []string
	err := scanDueRetriesOnce(ctx, client, key, nowUnix, 5, func(_ context.Context, payload QueuePayload) {
		firstPass = append(firstPass, payload.RequestID)
		if len(firstPass) == 2 {
			cancel()
		}
	})
	if err != context.Canceled {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if len(firstPass) != 2 {
		t.Fatalf("firstPass len = %d, want 2", len(firstPass))
	}

	// 剩余 3 条必须已写回 retry zset。
	remaining, err := client.ZCard(context.Background(), key).Result()
	if err != nil {
		t.Fatalf("ZCard failed: %v", err)
	}
	if remaining != 3 {
		t.Fatalf("requeued remaining count = %d, want 3", remaining)
	}

	// 新一轮扫描继续消费剩余 3 条，合计 5 条零重复零丢失。
	seen := map[string]int{}
	for _, id := range firstPass {
		seen[id]++
	}
	if err := scanDueRetriesOnce(context.Background(), client, key, nowUnix, 5, func(_ context.Context, payload QueuePayload) {
		seen[payload.RequestID]++
	}); err != nil {
		t.Fatalf("second scanDueRetriesOnce failed: %v", err)
	}
	if len(seen) != 5 {
		t.Fatalf("total unique consumed = %d, want 5 (%v)", len(seen), seen)
	}
	for id, cnt := range seen {
		if cnt != 1 {
			t.Fatalf("item %s consumed %d times, want 1", id, cnt)
		}
	}
}
