package repository

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"mfncanvas/internal/config"
	"github.com/redis/go-redis/v9"
)

var (
	redisClient *redis.Client
	redisOnce   sync.Once
	redisErr    error
)

// Redis 初始化并返回全局 Redis 客户端，连接失败时返回错误且不再重试。
func Redis() (*redis.Client, error) {
	redisOnce.Do(func() {
		client := redis.NewClient(&redis.Options{
			Addr:     config.Cfg.RedisAddr,
			Password: config.Cfg.RedisPassword,
			DB:       config.Cfg.RedisDB,
		})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := client.Ping(ctx).Err(); err != nil {
			_ = client.Close()
			redisErr = fmt.Errorf("连接 Redis(%s) 失败: %w", config.Cfg.RedisAddr, err)
			return
		}
		redisClient = client
	})
	return redisClient, redisErr
}

// RedisKey 拼接带统一前缀的 Redis Key。
func RedisKey(parts ...string) string {
	return config.Cfg.RedisPrefix + ":" + strings.Join(parts, ":")
}
