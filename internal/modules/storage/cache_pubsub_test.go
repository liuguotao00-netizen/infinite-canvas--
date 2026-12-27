package storage

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
)

func TestRuntimeCacheInvalidationAcrossInstancesViaRedis(t *testing.T) {
	server := miniredis.RunT(t)
	clientA := goredis.NewClient(&goredis.Options{Addr: server.Addr()})
	clientB := goredis.NewClient(&goredis.Options{Addr: server.Addr()})
	t.Cleanup(func() {
		_ = clientA.Close()
		_ = clientB.Close()
	})

	nodeA := NewRuntime()
	nodeB := NewRuntime()
	nodeA.SetRedisClient(clientA)
	nodeB.SetRedisClient(clientB)

	ctx, cancel := context.WithCancel(context.Background())
	doneA := make(chan error, 1)
	doneB := make(chan error, 1)
	go func() { doneA <- nodeA.RunCacheInvalidationListener(ctx) }()
	go func() { doneB <- nodeB.RunCacheInvalidationListener(ctx) }()
	t.Cleanup(func() {
		cancel()
		<-doneA
		<-doneB
	})

	// 等待 PubSub 订阅就绪。
	channel := StorageCacheInvalidationChannel()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if server.PubSubNumSub(channel)[channel] >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := server.PubSubNumSub(channel)[channel]; got < 2 {
		t.Fatalf("expected 2 subscribers on %s, got %d", channel, got)
	}

	_, epochA, _ := nodeA.Lookup("u1")
	nodeA.Store("u1", AccountFileStorageUsage{UsedBytes: 100}, epochA)
	nodeA.Store("u2", AccountFileStorageUsage{UsedBytes: 200}, epochA)

	_, epochB, _ := nodeB.Lookup("u1")
	nodeB.Store("u1", AccountFileStorageUsage{UsedBytes: 100}, epochB)
	nodeB.Store("u2", AccountFileStorageUsage{UsedBytes: 200}, epochB)

	// nodeA 失效 u1：本机立即失效，并通过 Redis 广播使 nodeB 的 u1 失效，同时保留 nodeB 的 u2。
	nodeA.Invalidate("u1")
	if _, _, ok := nodeA.Lookup("u1"); ok {
		t.Fatal("nodeA u1 should be invalidated locally")
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, _, ok := nodeB.Lookup("u1"); !ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, _, ok := nodeB.Lookup("u1"); ok {
		t.Fatal("nodeB u1 should be invalidated via Redis PubSub")
	}
	if got, _, ok := nodeB.Lookup("u2"); !ok || got.UsedBytes != 200 {
		t.Fatalf("nodeB u2 should remain cached, got=%+v ok=%v", got, ok)
	}

	// nodeB 广播全量失效（配置变更等）：nodeA 的 u2 也必须被清空。
	nodeB.InvalidateAll()
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, _, ok := nodeA.Lookup("u2"); !ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, _, ok := nodeA.Lookup("u2"); ok {
		t.Fatal("nodeA u2 should be cleared after nodeB.InvalidateAll()")
	}
}
