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
