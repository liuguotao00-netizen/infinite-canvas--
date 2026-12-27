package redis

import (
	"context"
	"crypto/tls"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"

	"mfncanvas/internal/platform/config"
)

func TestManagerCloseIsTerminalAndIsolated(t *testing.T) {
	first, second := NewManager(), NewManager()
	first.client = goredis.NewClient(&goredis.Options{})
	second.client = goredis.NewClient(&goredis.Options{})
	defer second.Close()
	other := second.client
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := first.Close(); err != nil {
				t.Error(err)
			}
			if c, err := first.Client(); c != nil || err == nil {
				t.Error("关闭后不能重新建立连接")
			}
			if c, err := second.Client(); c != other || err != nil {
				t.Error("另一实例的连接受到了影响")
			}
		}()
	}
	wg.Wait()
}

// TestManagerClientRecoversAfterCooldown 验证首次拨号失败后仅在 2s 退避窗内返回上次错误，
// 冷却结束后可自动重拨自愈，并配置稳健的超时与连接池参数。
func TestManagerClientRecoversAfterCooldown(t *testing.T) {
	// 占用并立即释放一个本地端口，构造必定连接拒绝的不可达地址。
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := ln.Addr().String()
	_ = ln.Close()

	prevAddr := config.Cfg.RedisAddr
	prevPass := config.Cfg.RedisPassword
	prevDB := config.Cfg.RedisDB
	t.Cleanup(func() {
		config.Cfg.RedisAddr = prevAddr
		config.Cfg.RedisPassword = prevPass
		config.Cfg.RedisDB = prevDB
	})

	config.Cfg.RedisAddr = deadAddr
	config.Cfg.RedisPassword = ""
	config.Cfg.RedisDB = 0

	now := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	manager := NewManager()
	manager.nowFn = func() time.Time { return now }
	defer manager.Close()

	// 首次拨号失败。
	client, firstErr := manager.Client()
	if client != nil || firstErr == nil {
		t.Fatalf("first dial should fail, got client=%v err=%v", client, firstErr)
	}

	// 启动可用 Redis 并将配置指向它，但在 2s 冷却窗内应直接返回上次错误，不发起拨号。
	mr := miniredis.RunT(t)
	config.Cfg.RedisAddr = mr.Addr()
	now = now.Add(time.Second)
	client, cooldownErr := manager.Client()
	if client != nil || cooldownErr != firstErr {
		t.Fatalf("inside cooldown must return cached lastErr, got client=%v err=%v", client, cooldownErr)
	}

	// 超过 2s 冷却窗后自动重拨并自愈成功。
	now = now.Add(2 * time.Second)
	client, err = manager.Client()
	if err != nil || client == nil {
		t.Fatalf("after cooldown Client() should recover, got client=%v err=%v", client, err)
	}
	if err := client.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("recovered redis client ping failed: %v", err)
	}

	// 校验显式超时与连接池配置。
	opts := client.Options()
	if opts.DialTimeout != 3*time.Second ||
		opts.ReadTimeout != 3*time.Second ||
		opts.WriteTimeout != 3*time.Second ||
		opts.PoolSize != 32 ||
		opts.MinIdleConns != 4 ||
		opts.ConnMaxIdleTime != 5*time.Minute {
		t.Fatalf("unexpected redis options: %+v", opts)
	}

	// 自愈后再次调用应复用同一客户端。
	secondClient, err := manager.Client()
	if err != nil || secondClient != client {
		t.Fatalf("subsequent Client() should reuse established client, got %v err=%v", secondClient, err)
	}
}

func TestBuildRedisOptionsConfiguresTLS12WhenEnabled(t *testing.T) {
	plain := buildRedisOptions(config.Config{RedisAddr: "127.0.0.1:6379", RedisTLS: false})
	if plain.TLSConfig != nil {
		t.Fatalf("TLSConfig should be nil when REDIS_TLS=false, got %+v", plain.TLSConfig)
	}
	secured := buildRedisOptions(config.Config{RedisAddr: "redis.example.com:6380", RedisTLS: true})
	if secured.TLSConfig == nil || secured.TLSConfig.MinVersion != tls.VersionTLS12 {
		t.Fatalf("TLSConfig should enforce TLS 1.2+ when REDIS_TLS=true, got %+v", secured.TLSConfig)
	}
}
