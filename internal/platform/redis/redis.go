// Package redis 管理进程级 Redis 连接：统一前缀 Key、就绪探针与关停释放。
// 画布实时同步、限流、会话与短信队列都依赖这里；不允许业务模块再自行创建连接或内存兜底。
package redis

import (
	"crypto/tls"
	"errors"
	"fmt"
	"mfncanvas/internal/platform/kernel"
	"strings"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"mfncanvas/internal/platform/config"
)

const (
	defaultRetryCooldown = 2 * time.Second
	redisDialTimeout     = 3 * time.Second
	redisReadTimeout     = 3 * time.Second
	redisWriteTimeout    = 3 * time.Second
	redisPoolSize        = 32
	redisMinIdleConns    = 4
	redisConnMaxIdleTime = 5 * time.Minute
)

var errRedisClosed = errors.New("Redis 已关闭")

// Manager 管理进程级 Redis 客户端连接。
// 显式关闭（closed）为终态不可恢复；瞬时拨号错误仅在退避冷却窗内短路，冷却过后自动重拨自愈。
type Manager struct {
	mu            sync.Mutex
	client        *goredis.Client
	closed        bool
	lastErr       error
	lastErrAt     time.Time
	retryCooldown time.Duration
	nowFn         func() time.Time
}

func NewManager() *Manager {
	return &Manager{
		retryCooldown: defaultRetryCooldown,
		nowFn:         time.Now,
	}
}

func (m *Manager) now() time.Time {
	if m.nowFn != nil {
		return m.nowFn()
	}
	return time.Now()
}

func (m *Manager) cooldown() time.Duration {
	if m.retryCooldown > 0 {
		return m.retryCooldown
	}
	return defaultRetryCooldown
}

// buildRedisOptions 按集中配置构造 Redis 客户端连接参数；开启 REDIS_TLS 时强制 TLS 1.2+。
func buildRedisOptions(cfg config.Config) *goredis.Options {
	opts := &goredis.Options{
		Addr:            cfg.RedisAddr,
		Password:        cfg.RedisPassword,
		DB:              cfg.RedisDB,
		DialTimeout:     redisDialTimeout,
		ReadTimeout:     redisReadTimeout,
		WriteTimeout:    redisWriteTimeout,
		PoolSize:        redisPoolSize,
		MinIdleConns:    redisMinIdleConns,
		ConnMaxIdleTime: redisConnMaxIdleTime,
	}
	if cfg.RedisTLS {
		opts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return opts
}

// Client 首次调用时惰性建立连接并 Ping；瞬时失败后在冷却窗内返回上次错误，冷却结束后自动重拨自愈。
func (m *Manager) Client() (*goredis.Client, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, errRedisClosed
	}
	if m.client != nil {
		return m.client, nil
	}
	if m.lastErr != nil && m.now().Sub(m.lastErrAt) < m.cooldown() {
		return nil, m.lastErr
	}
	next := goredis.NewClient(buildRedisOptions(config.Cfg))
	ctx, cancel := kernel.BoundedContext(5 * time.Second)
	defer cancel()
	if pingErr := next.Ping(ctx).Err(); pingErr != nil {
		_ = next.Close()
		m.lastErr = fmt.Errorf("连接 Redis(%s) 失败: %w", config.Cfg.RedisAddr, pingErr)
		m.lastErrAt = m.now()
		return nil, m.lastErr
	}
	m.client = next
	m.lastErr = nil
	m.lastErrAt = time.Time{}
	return m.client, nil
}

// Key 拼接带统一前缀与冒号分隔的 Redis Key。
func Key(parts ...string) string {
	return config.Cfg.RedisPrefix + ":" + strings.Join(parts, ":")
}

// Close 在进程关停时释放连接，关闭后禁止重新拨号。
func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	m.lastErr = errRedisClosed
	m.lastErrAt = time.Time{}
	if m.client == nil {
		return nil
	}
	closeErr := m.client.Close()
	m.client = nil
	return closeErr
}
