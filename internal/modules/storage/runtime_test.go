package storage

import (
	"errors"
	"sync"
	"testing"
)

func TestStorageIsolation(t *testing.T) {
	a, b := NewRuntime(), NewRuntime()
	_, e, _ := a.Lookup("u")
	a.Invalidate("u")
	a.Store("u", AccountFileStorageUsage{ReadOnly: true}, e)
	if _, _, ok := a.Lookup("u"); ok {
		t.Fatal("过期回填")
	}
	_, e, _ = a.Lookup("u")
	a.Store("u", AccountFileStorageUsage{ReadOnly: true}, e)
	if _, _, ok := b.Lookup("u"); ok {
		t.Fatal("状态泄漏")
	}
	var wg sync.WaitGroup
	count := 0
	for range 64 {
		wg.Add(1)
		go func() { defer wg.Done(); a.WithQuota("u", func() error { count++; return nil }) }()
	}
	wg.Wait()
	if count != 64 || len(a.quota.locks) != 0 {
		t.Fatal("配额锁未释放")
	}
	for range storageBreakerThreshold {
		a.Write("p", func() error { return errors.New("offline") })
	}
	success := func() error { return nil }
	if !IsCircuitOpen(a.Write("p", success)) || b.Write("p", success) != nil {
		t.Fatal("熔断泄漏")
	}
}

func TestRuntimeCacheEvictsLRUInsteadOfClearingAll(t *testing.T) {
	rt := newRuntimeWithCap(3)
	_, epoch, _ := rt.Lookup("u1")
	rt.Store("u1", AccountFileStorageUsage{UsedBytes: 1}, epoch)
	rt.Store("u2", AccountFileStorageUsage{UsedBytes: 2}, epoch)
	rt.Store("u3", AccountFileStorageUsage{UsedBytes: 3}, epoch)

	// 访问 u1 使其成为最近使用，此时最久未使用的是 u2。
	if got, _, ok := rt.Lookup("u1"); !ok || got.UsedBytes != 1 {
		t.Fatalf("u1 lookup failed: ok=%v got=%+v", ok, got)
	}
	// 写入 u4：应只淘汰 u2，保留 u1、u3、u4（绝不全量 clear）。
	rt.Store("u4", AccountFileStorageUsage{UsedBytes: 4}, epoch)
	if _, _, ok := rt.Lookup("u2"); ok {
		t.Fatal("least recently used u2 should have been evicted")
	}
	for _, id := range []string{"u1", "u3", "u4"} {
		if _, _, ok := rt.Lookup(id); !ok {
			t.Fatalf("hot entry %s should remain cached after LRU eviction", id)
		}
	}
}
