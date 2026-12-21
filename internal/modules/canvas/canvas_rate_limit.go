package canvas

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/go-redis/redis_rate/v10"
	goredis "github.com/redis/go-redis/v9"

	"mfncanvas/internal/platform/config"
	platformredis "mfncanvas/internal/platform/redis"
)

// RateLimitDecision 是画布限流检查结果：
// Allowed=false + RetryAfter>0 表示触发 429；Unavailable=true 表示限流基础设施不可用（写接口 fail-closed 返回 503）。
type RateLimitDecision struct {
	Allowed     bool
	RetryAfter  time.Duration
	Unavailable bool
}

// RateLimiter 是基于 Redis GCRA（redis_rate/v10）的画布限流器：
// 按「owner + 路由族」维度生成 key（不按单个画布拆分，避免跨画布绕过总量），多实例共享同一 Redis 计数；
// Redis 不可用或未配置时 fail-closed，写接口返回 503 而不是静默放行。
type RateLimiter struct {
	mu      sync.Mutex
	manager *platformredis.Manager
	client  *goredis.Client
	prefix  string
	limiter *redis_rate.Limiter
}

// NewRateLimiter 使用平台统一 Redis 连接管理器创建限流器（客户端懒加载）。
func NewRateLimiter(manager *platformredis.Manager) *RateLimiter {
	prefix := "canvas-rate"
	if raw := config.Cfg.RedisPrefix; raw != "" {
		prefix = raw + ":canvas-rate"
	}
	return &RateLimiter{manager: manager, prefix: prefix}
}

// NewRateLimiterWithClient 使用显式 Redis 客户端创建限流器，供测试与多实例场景注入。
func NewRateLimiterWithClient(client *goredis.Client, prefix string) *RateLimiter {
	if prefix == "" {
		prefix = "canvas-rate"
	}
	limiter := &RateLimiter{client: client, prefix: prefix}
	if client != nil {
		limiter.limiter = redis_rate.NewLimiter(client)
	}
	return limiter
}

func (l *RateLimiter) resolve() *redis_rate.Limiter {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.limiter != nil {
		return l.limiter
	}
	if l.manager == nil {
		return nil
	}
	client, err := l.manager.Client()
	if err != nil || client == nil {
		return nil
	}
	l.client = client
	l.limiter = redis_rate.NewLimiter(client)
	return l.limiter
}

// Check 按 GCRA 规则判断 owner+routeFamily 是否允许通过；limit/window 表示每窗口允许的请求数。
// Redis 不可用/客户端缺失/执行失败一律 fail-closed（Unavailable=true）。
func (l *RateLimiter) Check(ctx context.Context, ownerKey, routeFamily string, limit int, window time.Duration) RateLimitDecision {
	limiter := l.resolve()
	if limiter == nil {
		slog.Warn("canvas rate limiter unavailable, fail-closed", "owner", ownerKey, "route", routeFamily)
		return RateLimitDecision{Unavailable: true}
	}
	if limit <= 0 || window <= 0 {
		return RateLimitDecision{Allowed: true}
	}
	key := l.prefix + ":" + routeFamily + ":" + ownerKey
	result, err := limiter.Allow(ctx, key, redis_rate.Limit{Rate: limit, Burst: limit, Period: window})
	if err != nil {
		slog.Warn("canvas rate limiter check failed, fail-closed", "owner", ownerKey, "route", routeFamily, "err", err)
		return RateLimitDecision{Unavailable: true}
	}
	if result.Allowed > 0 {
		return RateLimitDecision{Allowed: true}
	}
	retry := result.RetryAfter
	if retry <= 0 {
		retry = window
	}
	return RateLimitDecision{RetryAfter: retry}
}
