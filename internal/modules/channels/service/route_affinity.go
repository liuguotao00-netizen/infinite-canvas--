package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"strings"
	"sync"
	"time"

	platformredis "mfncanvas/internal/platform/redis"
)

const (
	routeAffinityMaxLocalEntries = 32768
	routeAffinityRedisTimeout    = 150 * time.Millisecond
)

type routeAffinityEntry struct {
	routeID   string
	expiresAt time.Time
}

// RouteAffinityTracker 维护逻辑模型会话级渠道亲和性（进程内有界 TTL 缓存 + Redis 分布式共享）。
// 同一个 PromptCacheKey / 会话在 TTL 内优先命中同一条供应线路以最大化上游 Prompt Cache 命中率；
// Redis 不可用或超时时自动静默降级为进程内缓存，绝不阻塞选路。
type RouteAffinityTracker struct {
	mu      sync.Mutex
	entries map[string]routeAffinityEntry
	redis   *platformredis.Manager
	nowFn   func() time.Time
}

// NewRouteAffinityTracker 创建逻辑模型线路亲和追踪器；redisManager 为 nil 时仅使用进程内缓存。
func NewRouteAffinityTracker(redisManager *platformredis.Manager) *RouteAffinityTracker {
	return &RouteAffinityTracker{
		entries: make(map[string]routeAffinityEntry),
		redis:   redisManager,
		nowFn:   time.Now,
	}
}

func (t *RouteAffinityTracker) now() time.Time {
	if t != nil && t.nowFn != nil {
		return t.nowFn()
	}
	return time.Now()
}

func routeAffinityKey(logicalModelID, affinityKey string) string {
	logicalModelID = strings.TrimSpace(logicalModelID)
	affinityKey = strings.TrimSpace(affinityKey)
	if logicalModelID == "" || affinityKey == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(affinityKey))
	return logicalModelID + ":" + hex.EncodeToString(sum[:12])
}

func routeAffinityRedisKey(scopedKey string) string {
	return platformredis.Key("logical-route-affinity", scopedKey)
}

// Lookup 查询给定逻辑模型与亲和键上次成功绑定的线路 ID；未命中或已过期返回空字符串。
func (t *RouteAffinityTracker) Lookup(ctx context.Context, logicalModelID, affinityKey string) string {
	if t == nil {
		return ""
	}
	scopedKey := routeAffinityKey(logicalModelID, affinityKey)
	if scopedKey == "" {
		return ""
	}
	now := t.now()
	t.mu.Lock()
	if entry, exists := t.entries[scopedKey]; exists {
		if entry.expiresAt.After(now) {
			t.mu.Unlock()
			return entry.routeID
		}
		delete(t.entries, scopedKey)
	}
	t.mu.Unlock()

	if t.redis == nil {
		return ""
	}
	client, err := t.redis.Client()
	if err != nil {
		return ""
	}
	opCtx := ctx
	if opCtx == nil {
		opCtx = context.Background()
	}
	opCtx, cancel := context.WithTimeout(opCtx, routeAffinityRedisTimeout)
	defer cancel()

	routeID, getErr := client.Get(opCtx, routeAffinityRedisKey(scopedKey)).Result()
	if getErr != nil {
		return ""
	}
	routeID = strings.TrimSpace(routeID)
	if routeID == "" {
		return ""
	}
	// 回填短时本机热缓存，避免同会话密集连续步重复打 Redis。
	ttl, ttlErr := client.PTTL(opCtx, routeAffinityRedisKey(scopedKey)).Result()
	if ttlErr != nil || ttl <= 0 {
		ttl = 60 * time.Second
	}
	t.storeLocal(scopedKey, routeID, now.Add(ttl), now)
	return routeID
}

// Bind 绑定或刷新逻辑模型与亲和键的粘性目标线路。
func (t *RouteAffinityTracker) Bind(ctx context.Context, logicalModelID, affinityKey, routeID string, ttl time.Duration) {
	if t == nil || ttl <= 0 {
		return
	}
	scopedKey := routeAffinityKey(logicalModelID, affinityKey)
	routeID = strings.TrimSpace(routeID)
	if scopedKey == "" || routeID == "" {
		return
	}
	now := t.now()
	t.storeLocal(scopedKey, routeID, now.Add(ttl), now)

	if t.redis == nil {
		return
	}
	client, err := t.redis.Client()
	if err != nil {
		slog.Warn("logical route affinity redis unavailable", "key", scopedKey, "err", err)
		return
	}
	opCtx, cancel := detachSideEffectContext(ctx, routeSideEffectRedisTimeout)
	defer cancel()

	if setErr := client.Set(opCtx, routeAffinityRedisKey(scopedKey), routeID, ttl).Err(); setErr != nil {
		slog.Warn("logical route affinity redis set failed", "key", scopedKey, "err", setErr)
	}
}

func (t *RouteAffinityTracker) storeLocal(scopedKey, routeID string, expiresAt, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.entries) >= routeAffinityMaxLocalEntries {
		// 先清理已过期条目；若仍超上限则按任意键批量腾挪 10% 空间，保证有界内存占用。
		for k, entry := range t.entries {
			if !entry.expiresAt.After(now) {
				delete(t.entries, k)
			}
		}
		if len(t.entries) >= routeAffinityMaxLocalEntries {
			evictTarget := routeAffinityMaxLocalEntries / 10
			for k := range t.entries {
				delete(t.entries, k)
				evictTarget--
				if evictTarget <= 0 {
					break
				}
			}
		}
	}
	t.entries[scopedKey] = routeAffinityEntry{routeID: routeID, expiresAt: expiresAt}
}

// LookupKey 查询指定渠道与会话亲和键上次成功命中的 API Key ID，避免同会话多账号 Key 池轮询破坏 Prompt Cache。
func (t *RouteAffinityTracker) LookupKey(ctx context.Context, channelID, affinityKey string) string {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return ""
	}
	return t.Lookup(ctx, "chkey:"+channelID, affinityKey)
}

// BindKey 绑定或刷新指定渠道与会话亲和键的粘性 API Key ID。
func (t *RouteAffinityTracker) BindKey(ctx context.Context, channelID, affinityKey, keyID string, ttl time.Duration) {
	channelID = strings.TrimSpace(channelID)
	keyID = strings.TrimSpace(keyID)
	if channelID == "" || keyID == "" {
		return
	}
	t.Bind(ctx, "chkey:"+channelID, affinityKey, keyID, ttl)
}
