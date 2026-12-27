package service

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"

	platformredis "mfncanvas/internal/platform/redis"
)

const (
	routeCircuitAuthTTL             = 10 * time.Minute
	routeCircuitNotFoundTTL         = 10 * time.Minute
	routeCircuitRateLimitDefaultTTL = 30 * time.Second
	routeCircuitRateLimitMaxTTL     = 10 * time.Minute
	routeCircuitRedisTimeout        = 200 * time.Millisecond
)

// routeCircuitExtendLua 保证分布式熔断截止时间严格单调延长：
// 仅当新截止时间戳（毫秒）大于当前存储值时才覆写并更新 PX 过期时间，防止 30s 的 429 覆盖 10m 的 401/403。
const routeCircuitExtendLua = `
local cur = tonumber(redis.call('GET', KEYS[1]) or '0')
local nxt = tonumber(ARGV[1])
local ttl = tonumber(ARGV[2])
if nxt > cur then
	redis.call('SET', KEYS[1], ARGV[1], 'PX', ttl)
	return 1
end
return 0
`

// RouteCircuitBreaker 维护逻辑模型线路的短期健康熔断（进程内缓存 + Redis 分布式共享）：
//   - 上游返回 401/403：熔断渠道 10 分钟（channel:<channelID>）；
//   - 上游返回 404：熔断渠道模型 10 分钟（channel-model:<channelModelID>）；
//   - 上游返回 429：熔断渠道 30 秒（若上游提供合理 Retry-After 则按其时长，上限 10 分钟）；
//   - Redis 不可用时优雅降级为本机进程内熔断，绝不阻塞选路或路由模拟。
type RouteCircuitBreaker struct {
	mu           sync.Mutex
	blocked      map[string]time.Time
	redis        *platformredis.Manager
	extendScript *goredis.Script
	nowFn        func() time.Time
}

// NewRouteCircuitBreaker 创建分布式线路熔断器；redisManager 为 nil 时退化为进程内熔断。
func NewRouteCircuitBreaker(redisManager *platformredis.Manager) *RouteCircuitBreaker {
	return &RouteCircuitBreaker{
		blocked:      make(map[string]time.Time),
		redis:        redisManager,
		extendScript: goredis.NewScript(routeCircuitExtendLua),
		nowFn:        time.Now,
	}
}

func (b *RouteCircuitBreaker) now() time.Time {
	if b != nil && b.nowFn != nil {
		return b.nowFn()
	}
	return time.Now()
}

func routeHealthKey(key string) string {
	return platformredis.Key("logical-route-health", key)
}

// circuitBreakSpecForUpstreamStatus 根据上游 HTTP 状态码决定熔断维度与持续时长。
func circuitBreakSpecForUpstreamStatus(channelID, channelModelID string, statusCode int, retryAfter time.Duration) (string, time.Duration) {
	channelID = strings.TrimSpace(channelID)
	channelModelID = strings.TrimSpace(channelModelID)
	switch statusCode {
	case 401, 403:
		if channelID == "" {
			return "", 0
		}
		return "channel:" + channelID, routeCircuitAuthTTL
	case 404:
		if channelModelID == "" {
			return "", 0
		}
		return "channel-model:" + channelModelID, routeCircuitNotFoundTTL
	case 429:
		if channelID == "" {
			return "", 0
		}
		duration := routeCircuitRateLimitDefaultTTL
		if retryAfter > 0 {
			duration = retryAfter
			if duration > routeCircuitRateLimitMaxTTL {
				duration = routeCircuitRateLimitMaxTTL
			}
		}
		return "channel:" + channelID, duration
	default:
		return "", 0
	}
}

// RecordUpstreamFailure 根据上游明确失败状态码（401/403/404/429）写入进程内与 Redis 分布式熔断。
func (b *RouteCircuitBreaker) RecordUpstreamFailure(ctx context.Context, channelID, channelModelID string, statusCode int, retryAfter time.Duration) {
	if b == nil {
		return
	}
	key, duration := circuitBreakSpecForUpstreamStatus(channelID, channelModelID, statusCode, retryAfter)
	if key == "" || duration <= 0 {
		return
	}
	b.block(ctx, key, b.now().Add(duration))
}

func (b *RouteCircuitBreaker) block(ctx context.Context, key string, until time.Time) {
	if b == nil || strings.TrimSpace(key) == "" {
		return
	}
	now := b.now()
	effectiveUntil := until
	b.mu.Lock()
	if !until.After(now) {
		delete(b.blocked, key)
	} else {
		// 本地缓存同时作为 Redis 不可用时的降级，单调取 max(existing, until) 防止短窗口覆盖长熔断。
		if existing, exists := b.blocked[key]; exists && existing.After(effectiveUntil) {
			effectiveUntil = existing
		}
		b.blocked[key] = effectiveUntil
	}
	b.mu.Unlock()

	if b.redis == nil {
		return
	}
	client, err := b.redis.Client()
	if err != nil {
		slog.Warn("logical route circuit breaker redis unavailable", "key", key, "err", err)
		return
	}
	opCtx := ctx
	if opCtx == nil {
		opCtx = context.Background()
	}
	opCtx, cancel := context.WithTimeout(opCtx, routeCircuitRedisTimeout)
	defer cancel()
	ttl := effectiveUntil.Sub(now)
	if ttl <= 0 {
		if delErr := client.Del(opCtx, routeHealthKey(key)).Err(); delErr != nil {
			slog.Warn("logical route circuit breaker redis delete failed", "key", key, "err", delErr)
		}
		return
	}
	ttlMs := ttl.Milliseconds()
	if ttlMs <= 0 {
		ttlMs = 1
	}
	script := b.extendScript
	if script == nil {
		script = goredis.NewScript(routeCircuitExtendLua)
	}
	if runErr := script.Run(opCtx, client, []string{routeHealthKey(key)}, effectiveUntil.UnixMilli(), ttlMs).Err(); runErr != nil {
		slog.Warn("logical route circuit breaker redis extend failed", "key", key, "err", runErr)
	}
}

func parseRouteHealthUntilMillis(raw any) (int64, bool) {
	switch value := raw.(type) {
	case int64:
		return value, true
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return 0, false
		}
		return parsed, true
	case []byte:
		parsed, err := strconv.ParseInt(strings.TrimSpace(string(value)), 10, 64)
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

// IsRouteBlocked 检查线路关联的渠道、渠道模型或路由是否处于熔断窗口内。
func (b *RouteCircuitBreaker) IsRouteBlocked(ctx context.Context, route CachedLogicalRoute) bool {
	if b == nil {
		return false
	}
	keys := make([]string, 0, 3)
	if id := strings.TrimSpace(route.ChannelModel.ChannelID); id != "" {
		keys = append(keys, "channel:"+id)
	}
	if id := strings.TrimSpace(route.ChannelModel.ID); id != "" {
		keys = append(keys, "channel-model:"+id)
	}
	if id := strings.TrimSpace(route.Route.ID); id != "" {
		keys = append(keys, "route:"+id)
	}
	if len(keys) == 0 {
		return false
	}
	now := b.now()
	// 查表时会顺带清理已过期条目，必须使用写锁。
	b.mu.Lock()
	for _, key := range keys {
		until, exists := b.blocked[key]
		if !exists {
			continue
		}
		if !until.After(now) {
			delete(b.blocked, key)
			continue
		}
		b.mu.Unlock()
		return true
	}
	b.mu.Unlock()

	if b.redis == nil {
		return false
	}
	client, err := b.redis.Client()
	if err != nil {
		return false
	}
	opCtx := ctx
	if opCtx == nil {
		opCtx = context.Background()
	}
	opCtx, cancel := context.WithTimeout(opCtx, routeCircuitRedisTimeout)
	defer cancel()

	redisKeys := make([]string, len(keys))
	for i, key := range keys {
		redisKeys[i] = routeHealthKey(key)
	}
	values, mgetErr := client.MGet(opCtx, redisKeys...).Result()
	if mgetErr != nil {
		slog.Warn("logical route circuit breaker redis mget failed", "keys", keys, "err", mgetErr)
		return false
	}
	for i, key := range keys {
		if i >= len(values) || values[i] == nil {
			continue
		}
		millis, ok := parseRouteHealthUntilMillis(values[i])
		if !ok {
			slog.Warn("logical route circuit breaker redis value invalid", "key", key, "raw", values[i])
			continue
		}
		until := time.UnixMilli(millis)
		if until.After(now) {
			b.mu.Lock()
			if existing, exists := b.blocked[key]; !exists || until.After(existing) {
				b.blocked[key] = until
			}
			b.mu.Unlock()
			return true
		}
	}
	return false
}
