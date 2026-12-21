package storage

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestStorageBreakerOpensAfterThresholdAndIgnoresCanceled(t *testing.T) {
	breaker := newStorageBreaker(30 * time.Millisecond)
	key := "s3\x00https://s3.example.com\x00media"
	other := "oss\x00https://oss.example.com\x00media"
	writeErr := errors.New("write failed")

	// 取消请求不计入失败次数。
	if err := breaker.Execute(key, func() error { return context.Canceled }); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled err = %v", err)
	}
	for i := 0; i < storageBreakerThreshold-1; i++ {
		if err := breaker.Execute(key, func() error { return writeErr }); !errors.Is(err, writeErr) {
			t.Fatalf("failure %d err = %v", i, err)
		}
		if IsCircuitOpen(errors.New("probe")) {
			t.Fatal("unrelated error must not be treated as open circuit")
		}
		if breaker.breakerForKey(key).State() != 0 {
			t.Fatalf("breaker opened too early")
		}
	}
	if err := breaker.Execute(key, func() error { return writeErr }); !errors.Is(err, writeErr) {
		t.Fatalf("threshold failure err = %v", err)
	}
	if err := breaker.Execute(key, func() error { return nil }); !IsCircuitOpen(err) {
		t.Fatalf("expected open circuit, got %v", err)
	}
	// 不同存储目标互不影响。
	if err := breaker.Execute(other, func() error { return nil }); err != nil {
		t.Fatalf("other key err = %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	// 半开状态允许探测，成功后恢复关闭。
	if err := breaker.Execute(key, func() error { return nil }); err != nil {
		t.Fatalf("half-open probe err = %v", err)
	}
	if breaker.breakerForKey(key).State() != 0 {
		t.Fatalf("breaker did not close after successful probe")
	}
	if err := breaker.Execute(key, func() error { return nil }); err != nil {
		t.Fatalf("closed breaker err = %v", err)
	}
}

func TestStorageQuotaLockTableReclaimsAndSerializes(t *testing.T) {
	var table storageQuotaLockTable
	const workers = 32
	var active int32
	var maxActive int32
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lock, release := table.acquire("user-lock")
			lock.Lock()
			current := atomic.AddInt32(&active, 1)
			for {
				seen := atomic.LoadInt32(&maxActive)
				if current <= seen || atomic.CompareAndSwapInt32(&maxActive, seen, current) {
					break
				}
			}
			time.Sleep(time.Millisecond)
			atomic.AddInt32(&active, -1)
			lock.Unlock()
			release()
		}()
	}
	wg.Wait()
	if maxActive != 1 {
		t.Fatalf("max concurrent lock holders = %d, want 1", maxActive)
	}
	table.mu.Lock()
	defer table.mu.Unlock()
	if len(table.locks) != 0 {
		t.Fatalf("quota lock table leaked %d entries", len(table.locks))
	}
}
