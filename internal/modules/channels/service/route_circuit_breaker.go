package service

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/platform/observability"
	platformredis "mfncanvas/internal/platform/redis"
)

const (
	routeCircuitRedisTimeout     = 200 * time.Millisecond
	routeSideEffectRedisTimeout  = 3 * time.Second
	routeCircuitLocalCacheMaxTTL = 3 * time.Second
)

// detachSideEffectContext 基于 context.WithoutCancel 派生脱离上游请求取消信号的有界短超时上下文，
// 防止客户端断连或请求超时取消导致 Redis 熔断键、解封广播、策略广播与路由亲和绑定漏写。
func detachSideEffectContext(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	return context.WithTimeout(context.WithoutCancel(parent), timeout)
}

func routeCircuitClearedChannel() string {
	return platformredis.Key("channels", "circuit", "cleared")
}

// routeCircuitExtendLua 保证分布式熔断截止时间严格单调延长：
// 仅当新截止时间戳（毫秒）大于当前存储值时才覆写并更新 PX 过期时间，防止短窗口覆盖长熔断。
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

// circuitBlockEntry 同时保存真实熔断截止时间与有 Redis 时的短读缓存截止时间：
//   - 有 Redis 时本机读缓存最多保留 3s，保证多副本解封秒级一致；
//   - 当 Redis 临时不可用时，仍可优雅降级回退使用完整 until 窗口。
type circuitBlockEntry struct {
	until         time.Time
	cacheExpireAt time.Time
}

// RouteCircuitBreaker 维护逻辑模型线路与单把 API Key 的动态健康熔断（进程内短读缓存 + Redis 分布式共享 + Pub/Sub 解封广播）：
//   - 熔断策略快照统一由独立的 RoutePolicyHolder 持有与热更新，避免熔断器反向耦合策略存储；
//   - 支持 channel / channel-model / route / channel-key 四级粒度，Redis 不可用时优雅降级为本机进程内完整窗口熔断。
type RouteCircuitBreaker struct {
	mu           sync.Mutex
	blocked      map[string]circuitBlockEntry
	policyHolder *RoutePolicyHolder
	redis        *platformredis.Manager
	metrics      *observability.Metrics
	extendScript *goredis.Script
	nowFn        func() time.Time
}

// NewRouteCircuitBreaker 创建分布式线路熔断器并内置独立默认策略持有者。
func NewRouteCircuitBreaker(redisManager *platformredis.Manager) *RouteCircuitBreaker {
	return NewRouteCircuitBreakerWithPolicy(redisManager, NewRoutePolicyHolder(redisManager))
}

// NewRouteCircuitBreakerWithPolicy 使用共享的 RoutePolicyHolder 创建分布式线路熔断器，确保策略热更新与熔断判定单源一致。
func NewRouteCircuitBreakerWithPolicy(redisManager *platformredis.Manager, holder *RoutePolicyHolder) *RouteCircuitBreaker {
	if holder == nil {
		holder = NewRoutePolicyHolder(redisManager)
	}
	return &RouteCircuitBreaker{
		blocked:      make(map[string]circuitBlockEntry),
		policyHolder: holder,
		redis:        redisManager,
		extendScript: goredis.NewScript(routeCircuitExtendLua),
		nowFn:        time.Now,
	}
}

// SetMetrics 注入观测指标实例，用于上报渠道/密钥熔断触发次数。
func (b *RouteCircuitBreaker) SetMetrics(metrics *observability.Metrics) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.metrics = metrics
	b.mu.Unlock()
}

// Metrics 返回关联的观测指标实例（可为 nil）。
func (b *RouteCircuitBreaker) Metrics() *observability.Metrics {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.metrics
}

// PolicyHolder 返回熔断器关联的共享策略持有者。
func (b *RouteCircuitBreaker) PolicyHolder() *RoutePolicyHolder {
	if b == nil {
		return nil
	}
	return b.policyHolder
}

// SetPolicy 原子刷新当前生效的路由亲和、熔断与巡检策略快照。
func (b *RouteCircuitBreaker) SetPolicy(policy channelsdto.RoutePolicy) {
	if b == nil || b.policyHolder == nil {
		return
	}
	b.policyHolder.SetPolicy(policy)
}

// PolicySnapshot 返回当前生效的只读编译策略快照。
func (b *RouteCircuitBreaker) PolicySnapshot() *CompiledRoutePolicy {
	if b == nil || b.policyHolder == nil {
		return CompileRoutePolicy(DefaultRoutePolicy())
	}
	return b.policyHolder.Snapshot()
}

// Policy 返回当前生效的策略值副本。
func (b *RouteCircuitBreaker) Policy() channelsdto.RoutePolicy {
	return b.PolicySnapshot().Policy
}

// MaxFailoverAttempts 返回当前策略配置的无感切线最大尝试次数（1..5）。
func (b *RouteCircuitBreaker) MaxFailoverAttempts() int {
	if b == nil || b.policyHolder == nil {
		return defaultMaxFailoverAttempts
	}
	return b.policyHolder.MaxFailoverAttempts()
}

func (b *RouteCircuitBreaker) now() time.Time {
	if b != nil && b.nowFn != nil {
		return b.nowFn()
	}
	return time.Now()
}

func (b *RouteCircuitBreaker) makeLocalEntry(now, until time.Time) circuitBlockEntry {
	cacheExpire := until
	if b.redis != nil {
		capped := now.Add(routeCircuitLocalCacheMaxTTL)
		if cacheExpire.After(capped) {
			cacheExpire = capped
		}
	}
	return circuitBlockEntry{until: until, cacheExpireAt: cacheExpire}
}

func routeHealthKey(key string) string {
	return platformredis.Key("logical-route-health", key)
}

func circuitScopeMetricLabel(key string) string {
	switch {
	case strings.HasPrefix(key, "channel-key:"):
		return "channel_key"
	case strings.HasPrefix(key, "channel-model:"):
		return "channel_model"
	case strings.HasPrefix(key, "route:"):
		return "route"
	case strings.HasPrefix(key, "channel:"):
		return "channel"
	default:
		return "unknown"
	}
}

func circuitReasonMetricLabel(statusCode int, decision CircuitDecision) string {
	if decision.AutoDisableCode == channelsdto.ChannelKeyDisabledCodeQuotaKeyword {
		return "quota_keyword"
	}
	switch {
	case statusCode == 401:
		return "http_401"
	case statusCode == 403:
		return "http_403"
	case statusCode == 404:
		return "http_404"
	case statusCode == 429:
		return "http_429"
	case statusCode >= 500 && statusCode <= 599:
		return "http_5xx"
	case statusCode >= 400 && statusCode <= 499:
		return "http_4xx"
	default:
		return "other"
	}
}

// RecordUpstreamFailure 根据当前动态策略（不含单 Key 维度）写入进程内与 Redis 分布式熔断。
func (b *RouteCircuitBreaker) RecordUpstreamFailure(ctx context.Context, channelID, channelModelID string, statusCode int, errorText string, retryAfter time.Duration) {
	_ = b.RecordUpstreamFailureWithKey(ctx, channelID, channelModelID, "", statusCode, errorText, retryAfter)
}

// RecordUpstreamFailureWithKey 结合单 Key 维度判定并写入分布式熔断，同时返回是否需要持久自动停用单 Key。
func (b *RouteCircuitBreaker) RecordUpstreamFailureWithKey(ctx context.Context, channelID, channelModelID, channelKeyID string, statusCode int, errorText string, retryAfter time.Duration) CircuitDecision {
	if b == nil {
		return CircuitDecision{}
	}
	decision := b.PolicySnapshot().MatchCircuitDecisionWithKey(channelID, channelModelID, channelKeyID, statusCode, errorText, retryAfter)
	if decision.Key == "" || decision.Duration <= 0 {
		return decision
	}
	b.block(ctx, decision.Key, b.now().Add(decision.Duration))
	if metrics := b.Metrics(); metrics != nil {
		metrics.IncChannelCircuitTrip(circuitScopeMetricLabel(decision.Key), circuitReasonMetricLabel(statusCode, decision))
	}
	return decision
}

// ClearKeyCircuit 主动清除单把 API Key 的本地与 Redis 熔断窗口，并广播至集群所有副本即时清理本地读缓存。
func (b *RouteCircuitBreaker) ClearKeyCircuit(ctx context.Context, keyID string) {
	keyID = strings.TrimSpace(keyID)
	if b == nil || keyID == "" {
		return
	}
	b.block(ctx, "channel-key:"+keyID, time.Time{})
}

// ClearChannelCircuit 主动清除整条渠道的本地与 Redis 熔断窗口，并广播至集群所有副本即时清理本地读缓存。
func (b *RouteCircuitBreaker) ClearChannelCircuit(ctx context.Context, channelID string) {
	channelID = strings.TrimSpace(channelID)
	if b == nil || channelID == "" {
		return
	}
	b.block(ctx, "channel:"+channelID, time.Time{})
}

// StartCircuitClearSubscriber 订阅 Redis Pub/Sub 通道 channels:circuit:cleared，
// 在其他副本执行 ClearKeyCircuit / ClearChannelCircuit 后毫秒级清除本机 b.blocked 缓存，供 bootstrap.Lifecycle 启动。
func (b *RouteCircuitBreaker) StartCircuitClearSubscriber(ctx context.Context) error {
	if b == nil || b.redis == nil {
		return nil
	}
	channelName := routeCircuitClearedChannel()
	for ctx.Err() == nil {
		client, err := b.redis.Client()
		if err != nil {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(3 * time.Second):
				continue
			}
		}
		pubsub := client.Subscribe(ctx, channelName)
		ch := pubsub.Channel()
		for {
			select {
			case <-ctx.Done():
				_ = pubsub.Close()
				return nil
			case msg, ok := <-ch:
				if !ok {
					_ = pubsub.Close()
					goto reconnect
				}
				if clearedKey := strings.TrimSpace(msg.Payload); clearedKey != "" {
					b.mu.Lock()
					delete(b.blocked, clearedKey)
					b.mu.Unlock()
				}
			}
		}
	reconnect:
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
	return nil
}

func (b *RouteCircuitBreaker) publishCircuitCleared(ctx context.Context, client goredis.UniversalClient, key string) {
	if client == nil || strings.TrimSpace(key) == "" {
		return
	}
	opCtx, cancel := detachSideEffectContext(ctx, routeSideEffectRedisTimeout)
	defer cancel()
	if err := client.Publish(opCtx, routeCircuitClearedChannel(), key).Err(); err != nil {
		slog.Warn("logical route circuit breaker redis publish cleared failed", "key", key, "err", err)
	}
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
		// 本地缓存同时作为 Redis 不可用时的降级，单调取 max(existing, until) 防止短窗口覆盖长熔断；
		// 有 Redis 时读缓存刷新时间上限截断为 3s，确保多副本解封快速一致。
		if existing, exists := b.blocked[key]; exists && existing.until.After(effectiveUntil) {
			effectiveUntil = existing.until
		}
		b.blocked[key] = b.makeLocalEntry(now, effectiveUntil)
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
	opCtx, cancel := detachSideEffectContext(ctx, routeSideEffectRedisTimeout)
	defer cancel()
	ttl := effectiveUntil.Sub(now)
	if ttl <= 0 {
		if delErr := client.Del(opCtx, routeHealthKey(key)).Err(); delErr != nil {
			slog.Warn("logical route circuit breaker redis delete failed", "key", key, "err", delErr)
		}
		b.publishCircuitCleared(ctx, client, key)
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

func (b *RouteCircuitBreaker) blockedUntil(ctx context.Context, key string) (time.Time, bool) {
	if b == nil || strings.TrimSpace(key) == "" {
		return time.Time{}, false
	}
	now := b.now()
	var fallbackUntil time.Time
	hasFallback := false

	b.mu.Lock()
	if entry, exists := b.blocked[key]; exists {
		if !entry.until.After(now) {
			delete(b.blocked, key)
		} else if b.redis == nil || entry.cacheExpireAt.After(now) {
			b.mu.Unlock()
			return entry.until, true
		} else {
			// 有 Redis 且本地 3s 读缓存到期：先记录完整 until 以便 Redis 故障时降级回退。
			fallbackUntil = entry.until
			hasFallback = true
		}
	}
	b.mu.Unlock()

	if b.redis == nil {
		return time.Time{}, false
	}
	client, err := b.redis.Client()
	if err != nil {
		if hasFallback {
			return fallbackUntil, true
		}
		return time.Time{}, false
	}
	opCtx := ctx
	if opCtx == nil {
		opCtx = context.Background()
	}
	opCtx, cancel := context.WithTimeout(opCtx, routeCircuitRedisTimeout)
	defer cancel()
	raw, err := client.Get(opCtx, routeHealthKey(key)).Result()
	if err != nil {
		if errors.Is(err, goredis.Nil) {
			// Redis 明确无键说明其他副本已解封或自然过期，立即清理本机残留缓存。
			b.mu.Lock()
			delete(b.blocked, key)
			b.mu.Unlock()
			return time.Time{}, false
		}
		// Redis 临时故障：回退本机完整熔断窗口。
		if hasFallback {
			return fallbackUntil, true
		}
		return time.Time{}, false
	}
	untilMs, ok := parseRouteHealthUntilMillis(raw)
	if !ok {
		return time.Time{}, false
	}
	until := time.UnixMilli(untilMs)
	if !until.After(now) {
		b.mu.Lock()
		delete(b.blocked, key)
		b.mu.Unlock()
		return time.Time{}, false
	}
	b.mu.Lock()
	b.blocked[key] = b.makeLocalEntry(now, until)
	b.mu.Unlock()
	return until, true
}

// IsKeyBlocked 判断单把 API Key 当前是否处于熔断冷却窗口内。
func (b *RouteCircuitBreaker) IsKeyBlocked(ctx context.Context, keyID string) bool {
	keyID = strings.TrimSpace(keyID)
	if b == nil || keyID == "" {
		return false
	}
	_, blocked := b.blockedUntil(ctx, "channel-key:"+keyID)
	return blocked
}

// IsChannelBlocked 判断整条渠道当前是否处于渠道级熔断窗口内。
func (b *RouteCircuitBreaker) IsChannelBlocked(ctx context.Context, channelID string) bool {
	channelID = strings.TrimSpace(channelID)
	if b == nil || channelID == "" {
		return false
	}
	_, blocked := b.blockedUntil(ctx, "channel:"+channelID)
	return blocked
}

// KeyCoolingRemainingSeconds 返回单把 Key 距离熔断解封的剩余秒数（未熔断返回 0）。
func (b *RouteCircuitBreaker) KeyCoolingRemainingSeconds(ctx context.Context, keyID string) int64 {
	keyID = strings.TrimSpace(keyID)
	if b == nil || keyID == "" {
		return 0
	}
	until, blocked := b.blockedUntil(ctx, "channel-key:"+keyID)
	if !blocked {
		return 0
	}
	secs := int64(until.Sub(b.now()).Seconds())
	if secs < 1 {
		return 1
	}
	return secs
}

// anyKeyBlocked 批量检查任意一个熔断键是否有效（本地短缓存优先 + 单次 Redis MGet）。
func (b *RouteCircuitBreaker) anyKeyBlocked(ctx context.Context, keys []string) bool {
	if b == nil || len(keys) == 0 {
		return false
	}
	now := b.now()
	fallbackBlocked := false
	b.mu.Lock()
	for _, key := range keys {
		entry, exists := b.blocked[key]
		if !exists {
			continue
		}
		if !entry.until.After(now) {
			delete(b.blocked, key)
			continue
		}
		if b.redis == nil || entry.cacheExpireAt.After(now) {
			b.mu.Unlock()
			return true
		}
		fallbackBlocked = true
	}
	b.mu.Unlock()

	if b.redis == nil {
		return false
	}
	client, err := b.redis.Client()
	if err != nil {
		return fallbackBlocked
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
		return fallbackBlocked
	}
	blocked := false
	b.mu.Lock()
	for i, key := range keys {
		if i >= len(values) || values[i] == nil {
			delete(b.blocked, key)
			continue
		}
		untilMs, ok := parseRouteHealthUntilMillis(values[i])
		if !ok {
			delete(b.blocked, key)
			continue
		}
		until := time.UnixMilli(untilMs)
		if !until.After(now) {
			delete(b.blocked, key)
			continue
		}
		b.blocked[key] = b.makeLocalEntry(now, until)
		blocked = true
	}
	b.mu.Unlock()
	return blocked
}

// allKeysBlocked 批量判断一组单 Key 熔断键是否全部处于熔断中（本地短缓存优先 + 单次 Redis MGet，消除串行 N 次 GET）。
func (b *RouteCircuitBreaker) allKeysBlocked(ctx context.Context, keyIDs []string) bool {
	if b == nil || len(keyIDs) == 0 {
		return false
	}
	now := b.now()
	needRedis := make([]string, 0, len(keyIDs))
	fallbackByKey := make(map[string]bool, len(keyIDs))

	b.mu.Lock()
	for _, rawID := range keyIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		key := "channel-key:" + id
		entry, exists := b.blocked[key]
		if !exists {
			if b.redis == nil {
				b.mu.Unlock()
				return false
			}
			needRedis = append(needRedis, key)
			continue
		}
		if !entry.until.After(now) {
			delete(b.blocked, key)
			if b.redis == nil {
				b.mu.Unlock()
				return false
			}
			needRedis = append(needRedis, key)
			continue
		}
		if b.redis != nil && !entry.cacheExpireAt.After(now) {
			needRedis = append(needRedis, key)
			fallbackByKey[key] = true
		}
	}
	b.mu.Unlock()

	if len(needRedis) == 0 {
		return true
	}
	if b.redis == nil {
		return false
	}
	client, err := b.redis.Client()
	if err != nil {
		// Redis 故障降级：仅当所有待查键在本机仍处于完整熔断窗口内时才判定全池阻塞。
		for _, key := range needRedis {
			if !fallbackByKey[key] {
				return false
			}
		}
		return true
	}
	opCtx := ctx
	if opCtx == nil {
		opCtx = context.Background()
	}
	opCtx, cancel := context.WithTimeout(opCtx, routeCircuitRedisTimeout)
	defer cancel()

	redisKeys := make([]string, len(needRedis))
	for i, key := range needRedis {
		redisKeys[i] = routeHealthKey(key)
	}
	values, mgetErr := client.MGet(opCtx, redisKeys...).Result()
	if mgetErr != nil {
		slog.Warn("logical route circuit breaker redis mget keys failed", "count", len(needRedis), "err", mgetErr)
		for _, key := range needRedis {
			if !fallbackByKey[key] {
				return false
			}
		}
		return true
	}
	allBlocked := true
	b.mu.Lock()
	for i, key := range needRedis {
		if i >= len(values) || values[i] == nil {
			delete(b.blocked, key)
			allBlocked = false
			continue
		}
		untilMs, ok := parseRouteHealthUntilMillis(values[i])
		if !ok {
			delete(b.blocked, key)
			allBlocked = false
			continue
		}
		until := time.UnixMilli(untilMs)
		if !until.After(now) {
			delete(b.blocked, key)
			allBlocked = false
			continue
		}
		b.blocked[key] = b.makeLocalEntry(now, until)
	}
	b.mu.Unlock()
	return allBlocked
}

// IsRouteBlocked 检查线路关联的渠道、渠道模型、路由是否熔断；
// 若渠道配置了密钥池但全部 Key 均已停用/自动停用（AllKeysExhausted），或全部启用 Key 均处于单 Key 熔断窗口内（单次批量 MGet），则视为该线路耗尽阻塞。
func (b *RouteCircuitBreaker) IsRouteBlocked(ctx context.Context, route CachedLogicalRoute) bool {
	if route.AllKeysExhausted {
		return true
	}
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
	if b.anyKeyBlocked(ctx, keys) {
		return true
	}
	if len(route.ActiveKeyIDs) == 0 {
		return false
	}
	return b.allKeysBlocked(ctx, route.ActiveKeyIDs)
}
