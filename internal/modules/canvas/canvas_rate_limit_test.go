package canvas

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
)

func newRateLimitedRedis(t *testing.T) (*miniredis.Miniredis, *goredis.Client) {
	t.Helper()
	server := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return server, client
}

// TestCanvasRateLimiterGCRA 验证 GCRA 计数、429 拒绝、RetryAfter 与窗口恢复。
func TestCanvasRateLimiterGCRA(t *testing.T) {
	server, client := newRateLimitedRedis(t)
	limiter := NewRateLimiterWithClient(client, "test")
	ctx := context.Background()
	if decision := limiter.Check(ctx, "u1", "write", 2, time.Minute); !decision.Allowed || decision.Unavailable {
		t.Fatalf("first request decision=%+v", decision)
	}
	if decision := limiter.Check(ctx, "u1", "write", 2, time.Minute); !decision.Allowed {
		t.Fatalf("second request decision=%+v", decision)
	}
	if decision := limiter.Check(ctx, "u1", "write", 2, time.Minute); decision.Allowed || decision.Unavailable || decision.RetryAfter <= 0 {
		t.Fatalf("third request within limit should be rejected (429) with retry-after: %+v", decision)
	}
	// 同 owner 不同路由族/不同 owner 独立计数；不因 canvasID 拆分而被绕过。
	if decision := limiter.Check(ctx, "u1", "lease", 2, time.Minute); !decision.Allowed {
		t.Fatalf("different route family should have independent quota: %+v", decision)
	}
	if decision := limiter.Check(ctx, "u2", "write", 2, time.Minute); !decision.Allowed {
		t.Fatalf("different owner should have independent quota: %+v", decision)
	}
	server.FastForward(2 * time.Minute)
	if decision := limiter.Check(ctx, "u1", "write", 2, time.Minute); !decision.Allowed {
		t.Fatalf("quota should recover after window: %+v", decision)
	}
}

// TestCanvasRateLimiterSharedAcrossInstances 验证多实例共享 Redis 限流状态。
func TestCanvasRateLimiterSharedAcrossInstances(t *testing.T) {
	server, _ := newRateLimitedRedis(t)
	clientA := goredis.NewClient(&goredis.Options{Addr: server.Addr()})
	clientB := goredis.NewClient(&goredis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = clientA.Close(); _ = clientB.Close() })
	instanceA := NewRateLimiterWithClient(clientA, "shared")
	instanceB := NewRateLimiterWithClient(clientB, "shared")
	ctx := context.Background()
	if decision := instanceA.Check(ctx, "u1", "lease", 1, time.Minute); !decision.Allowed {
		t.Fatalf("instance A first request should pass: %+v", decision)
	}
	if decision := instanceB.Check(ctx, "u1", "lease", 1, time.Minute); decision.Allowed {
		t.Fatalf("instance B should observe shared quota exhausted: %+v", decision)
	}
}

// TestCanvasRateLimiterFailsClosed 验证 Redis 未配置/不可用时 fail-closed。
func TestCanvasRateLimiterFailsClosed(t *testing.T) {
	limiter := NewRateLimiterWithClient(nil, "test")
	if decision := limiter.Check(context.Background(), "u1", "write", 1, time.Minute); decision.Allowed || !decision.Unavailable {
		t.Fatalf("limiter without redis should fail closed: %+v", decision)
	}
	var nilLimiter *RateLimiter
	if decision := nilLimiter.Check(context.Background(), "u1", "write", 1, time.Minute); decision.Allowed || !decision.Unavailable {
		t.Fatalf("nil limiter should fail closed: %+v", decision)
	}
	server, client := newRateLimitedRedis(t)
	broken := NewRateLimiterWithClient(client, "test")
	server.Close()
	if decision := broken.Check(context.Background(), "u1", "write", 1, time.Minute); decision.Allowed || !decision.Unavailable {
		t.Fatalf("redis error should fail closed: %+v", decision)
	}
}
