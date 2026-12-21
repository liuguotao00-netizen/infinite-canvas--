// Package redis 管理进程级 Redis 连接：统一前缀 Key、就绪探针与关停释放。
// 画布实时同步、限流、会话与短信队列都依赖这里；不允许业务模块再自行创建连接或内存兜底。
package redis

import (
	"errors"
	"fmt"
	"mfncanvas/internal/platform/kernel"
	"strings"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"mfncanvas/internal/platform/config"
)

type Manager struct {
	mu     sync.Mutex
	client *goredis.Client
	err    error
}

func NewManager() *Manager { return &Manager{} }

// Client 首次调用时惰性建立连接并 Ping；失败后保持错误，避免启动阶段反复阻塞。
func (m *Manager) Client() (*goredis.Client, error) {

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.client != nil {
		return m.client, nil
	}
	if m.err != nil {
		return nil, m.err
	}
	next := goredis.NewClient(&goredis.Options{
		Addr:     config.Cfg.RedisAddr,
		Password: config.Cfg.RedisPassword,
		DB:       config.Cfg.RedisDB,
	})
	ctx, cancel := kernel.BoundedContext(5 * time.Second)
	defer cancel()
	if pingErr := next.Ping(ctx).Err(); pingErr != nil {
		_ = next.Close()
		m.err = fmt.Errorf("连接 Redis(%s) 失败: %w", config.Cfg.RedisAddr, pingErr)
		return nil, m.err
	}
	m.client = next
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
	if m.client == nil {
		m.err = errors.New("Redis 已关闭")
		return nil
	}
	closeErr := m.client.Close()
	m.client = nil
	m.err = errors.New("Redis 已关闭")
	return closeErr
}
