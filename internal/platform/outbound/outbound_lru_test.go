package outbound

import (
	"net/http"
	"testing"
	"time"
)

func TestPoolProxyTransportLRUEviction(t *testing.T) {
	pool := NewPool()
	defer pool.Close()
	pool.maxProxies = 2

	t1, err := pool.proxyTransport("http://127.0.0.1:8001")
	if err != nil || t1 == nil {
		t.Fatalf("proxy1 failed: %v", err)
	}
	t2, err := pool.proxyTransport("http://127.0.0.1:8002")
	if err != nil || t2 == nil {
		t.Fatalf("proxy2 failed: %v", err)
	}
	// 访问 proxy1 刷新 LRU 顺序，使 proxy2 成为队尾淘汰目标。
	t1Again, err := pool.proxyTransport("http://127.0.0.1:8001")
	if err != nil || t1Again != t1 {
		t.Fatalf("expected cached proxy1 transport")
	}
	t3, err := pool.proxyTransport("http://127.0.0.1:8003")
	if err != nil || t3 == nil {
		t.Fatalf("proxy3 failed: %v", err)
	}

	pool.mu.Lock()
	defer pool.mu.Unlock()
	if len(pool.proxies) != 2 {
		t.Fatalf("pool.proxies len = %d, want 2", len(pool.proxies))
	}
	if _, exists := pool.proxies["http://127.0.0.1:8002"]; exists {
		t.Fatal("least recently used proxy2 should have been evicted")
	}
	if _, exists := pool.proxies["http://127.0.0.1:8001"]; !exists {
		t.Fatal("recently used proxy1 should be retained")
	}
	if _, exists := pool.proxies["http://127.0.0.1:8003"]; !exists {
		t.Fatal("newest proxy3 should be retained")
	}
}

func TestLoopbackHTTPClientReusesSharedTransport(t *testing.T) {
	c1 := LoopbackHTTPClient(5 * time.Second)
	c2 := LoopbackHTTPClient(10 * time.Second)
	t1, ok1 := c1.Transport.(*http.Transport)
	t2, ok2 := c2.Transport.(*http.Transport)
	if !ok1 || !ok2 || t1 == nil || t1 != t2 {
		t.Fatalf("LoopbackHTTPClient must reuse shared transport, got %p vs %p", t1, t2)
	}
	if c1.Timeout != 5*time.Second || c2.Timeout != 10*time.Second {
		t.Fatalf("per-client timeout mismatch: %v / %v", c1.Timeout, c2.Timeout)
	}
}
