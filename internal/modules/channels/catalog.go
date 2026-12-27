package channels

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"

	"mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
)

const (
	routeCatalogTTL             = 30 * time.Second
	routeCatalogMaxStale        = 5 * time.Minute
	routeCatalogRetryBackoff    = 2 * time.Second
	catalogPubSubPublishTimeout = 2 * time.Second
	catalogPubSubReconnectDelay = time.Second
)

type catalogState[T any] struct {
	snapshot *T
	loadedAt time.Time
	retryAt  time.Time
	failure  error
	gen      uint64
}

// Catalog 缓存逻辑模型与渠道价档路由快照：
// 1. 热路径采用 atomic.Pointer 无锁读，消除并发查表锁竞争；
// 2. 刷新走 singleflight 去重，加载 DB 时绝不持有任何互斥锁；
// 3. 轻量 commitMu + 单调代次 gen 保证失效返回后，飞行中的旧加载绝不会回填过期快照；
// 4. 可选挂接 Redis Pub/Sub 实现跨实例失效广播，未挂接时优雅退化为本机失效。
type Catalog[T any] struct {
	state    atomic.Pointer[catalogState[T]]
	gen      atomic.Uint64
	commitMu sync.Mutex
	group    singleflight.Group

	pubsubMu   sync.RWMutex
	redis      *platformredis.Manager
	instanceID string
	channel    string
	logger     *slog.Logger
}

// AttachRedis 挂接 Redis Pub/Sub 跨实例失效广播；未调用或传入 nil 时保持纯本机模式。
func (c *Catalog[T]) AttachRedis(redisManager *platformredis.Manager, instanceID string, logger *slog.Logger) {
	if c == nil || redisManager == nil {
		return
	}
	instanceID = strings.TrimSpace(instanceID)
	if instanceID == "" {
		instanceID = uuid.NewString()
	}
	if logger == nil {
		logger = slog.Default()
	}
	c.pubsubMu.Lock()
	c.redis = redisManager
	c.instanceID = instanceID
	c.channel = platformredis.Key("channels", "catalog", "invalidate")
	c.logger = logger
	c.pubsubMu.Unlock()
}

// Generation 返回当前目录缓存代次，每次失效递增 1（供监控与测试验证批量操作合并失效次数）。
func (c *Catalog[T]) Generation() uint64 {
	if c == nil {
		return 0
	}
	return c.gen.Load()
}

// InvalidateLocal 仅失效本机快照并推进代次，同时遗忘飞行中的 singleflight key，
// 保证失效返回后的新请求立即触发新加载且不会被旧加载结果污染。
func (c *Catalog[T]) InvalidateLocal() {
	c.commitMu.Lock()
	c.gen.Add(1)
	c.state.Store(nil)
	c.commitMu.Unlock()
	c.group.Forget("refresh")
}

// Invalidate 失效本机路由快照，并在配置 Redis 时向其他实例广播失效通知。
func (c *Catalog[T]) Invalidate() {
	c.InvalidateLocal()
	c.publishInvalidation()
}

func (c *Catalog[T]) publishInvalidation() {
	c.pubsubMu.RLock()
	redisManager := c.redis
	channel := c.channel
	instanceID := c.instanceID
	logger := c.logger
	c.pubsubMu.RUnlock()
	if redisManager == nil || channel == "" {
		return
	}
	client, err := redisManager.Client()
	if err != nil {
		if logger != nil {
			logger.Warn("channel catalog invalidation publish skipped: redis unavailable", "err", err)
		}
		return
	}
	ctx, cancel := kernel.BoundedContext(catalogPubSubPublishTimeout)
	defer cancel()
	if err := client.Publish(ctx, channel, instanceID).Err(); err != nil && logger != nil {
		logger.Warn("channel catalog invalidation publish failed", "channel", channel, "err", err)
	}
}

// RunInvalidationListener 订阅跨实例渠道目录失效频道；断线自动退避重连，ctx 取消后退出。
func (c *Catalog[T]) RunInvalidationListener(ctx context.Context) error {
	c.pubsubMu.RLock()
	redisManager := c.redis
	channel := c.channel
	selfID := c.instanceID
	logger := c.logger
	c.pubsubMu.RUnlock()
	if redisManager == nil || channel == "" {
		<-ctx.Done()
		return nil
	}
	reconnectTimer := time.NewTimer(catalogPubSubReconnectDelay)
	reconnectTimer.Stop()
	defer reconnectTimer.Stop()
	waitReconnect := func() bool {
		reconnectTimer.Reset(catalogPubSubReconnectDelay)
		select {
		case <-ctx.Done():
			return false
		case <-reconnectTimer.C:
			return true
		}
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		client, err := redisManager.Client()
		if err != nil {
			if logger != nil {
				logger.Warn("channel catalog pubsub client unavailable", "err", err)
			}
			if !waitReconnect() {
				return nil
			}
			continue
		}
		pubsub := client.Subscribe(ctx, channel)
		if _, err := pubsub.Receive(ctx); err != nil {
			_ = pubsub.Close()
			if ctx.Err() != nil {
				return nil
			}
			if logger != nil {
				logger.Warn("channel catalog pubsub subscribe failed", "channel", channel, "err", err)
			}
			if !waitReconnect() {
				return nil
			}
			continue
		}
		ch := pubsub.Channel()
		disconnected := false
		for !disconnected {
			select {
			case <-ctx.Done():
				_ = pubsub.Close()
				return nil
			case msg, ok := <-ch:
				if !ok {
					disconnected = true
					break
				}
				if msg == nil {
					continue
				}
				sender := strings.TrimSpace(msg.Payload)
				if sender != "" && sender == selfID {
					continue
				}
				c.InvalidateLocal()
			}
		}
		_ = pubsub.Close()
		if ctx.Err() != nil {
			return nil
		}
		if logger != nil {
			logger.Warn("channel catalog pubsub disconnected; reconnecting", "channel", channel)
		}
		if !waitReconnect() {
			return nil
		}
	}
}

func (c *Catalog[T]) Get(load func() (*T, error)) (*T, error) {
	now := time.Now()
	if st := c.state.Load(); st != nil {
		if st.snapshot != nil && now.Sub(st.loadedAt) < routeCatalogTTL {
			return st.snapshot, nil
		}
		if st.failure != nil && now.Before(st.retryAt) {
			if st.snapshot != nil && now.Sub(st.loadedAt) <= routeCatalogMaxStale {
				return st.snapshot, nil
			}
			return nil, st.failure
		}
	}

	result, err, _ := c.group.Do("refresh", func() (any, error) {
		startGen := c.gen.Load()
		now := time.Now()
		prev := c.state.Load()
		if prev != nil && prev.gen == startGen {
			if prev.snapshot != nil && now.Sub(prev.loadedAt) < routeCatalogTTL {
				return prev.snapshot, nil
			}
			if prev.failure != nil && now.Before(prev.retryAt) {
				if prev.snapshot != nil && now.Sub(prev.loadedAt) <= routeCatalogMaxStale {
					return prev.snapshot, nil
				}
				return nil, prev.failure
			}
		}

		// 不持有任何锁执行 DB 加载，由 singleflight 去重合并并发刷新。
		v, loadErr := load()
		if loadErr == nil {
			next := &catalogState[T]{
				snapshot: v,
				loadedAt: time.Now(),
				gen:      startGen,
			}
			c.commitMu.Lock()
			if c.gen.Load() == startGen {
				c.state.Store(next)
			}
			c.commitMu.Unlock()
			return v, nil
		}

		slog.Warn(fmt.Sprintf("load route catalog failed err=%v", loadErr))
		failedAt := time.Now()
		var fallback *T
		var fallbackLoadedAt time.Time
		c.commitMu.Lock()
		if c.gen.Load() == startGen {
			current := c.state.Load()
			if current != nil && current.snapshot != nil {
				fallback = current.snapshot
				fallbackLoadedAt = current.loadedAt
			}
			c.state.Store(&catalogState[T]{
				snapshot: fallback,
				loadedAt: fallbackLoadedAt,
				retryAt:  failedAt.Add(routeCatalogRetryBackoff),
				failure:  loadErr,
				gen:      startGen,
			})
		}
		c.commitMu.Unlock()
		if fallback != nil && time.Since(fallbackLoadedAt) <= routeCatalogMaxStale {
			return fallback, nil
		}
		return nil, loadErr
	})
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, nil
	}
	return result.(*T), nil
}
