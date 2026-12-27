package storage

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
)

const (
	storageCachePublishTimeout = 2 * time.Second
	storageCacheReconnectDelay = time.Second
)

// StorageCacheInvalidationChannel 返回带统一命名空间前缀的多实例存储缓存失效 Redis PubSub 频道。
func StorageCacheInvalidationChannel() string {
	return platformredis.Key("storage", "cache-invalidate", "v1")
}

type storageCacheInvalidationPayload struct {
	Sender string `json:"sender,omitempty"`
	UserID string `json:"userId,omitempty"`
}

// SetRedisClient 注入跨实例缓存失效广播所需的 Redis 客户端；传入 nil 退化为纯本机失效模式。
func (r *Runtime) SetRedisClient(client *goredis.Client) {
	if r == nil {
		return
	}
	r.pubsubMu.Lock()
	if strings.TrimSpace(r.instanceID) == "" {
		r.instanceID = uuid.NewString()
	}
	r.redis = client
	r.pubsubMu.Unlock()
}

func (r *Runtime) redisPubSubState() (*goredis.Client, string) {
	r.pubsubMu.RLock()
	client := r.redis
	sender := r.instanceID
	r.pubsubMu.RUnlock()
	return client, sender
}

func (r *Runtime) publishCacheInvalidation(userID string) {
	client, sender := r.redisPubSubState()
	if client == nil {
		return
	}
	raw, err := json.Marshal(storageCacheInvalidationPayload{
		Sender: sender,
		UserID: userID,
	})
	if err != nil {
		return
	}
	ctx, cancel := kernel.BoundedContext(storageCachePublishTimeout)
	defer cancel()
	channel := StorageCacheInvalidationChannel()
	if err := client.Publish(ctx, channel, string(raw)).Err(); err != nil {
		slog.Warn("storage cache invalidation publish failed", "channel", channel, "err", err)
	}
}

// RunCacheInvalidationListener 订阅 Redis PubSub 存储缓存失效频道并在收到远端消息时失效本机缓存。
// 未注入 Redis 客户端时仅阻塞等待 ctx 取消；断线自动退避重连，ctx 取消后退出。
func (r *Runtime) RunCacheInvalidationListener(ctx context.Context) error {
	if r == nil {
		<-ctx.Done()
		return nil
	}
	client, selfID := r.redisPubSubState()
	if client == nil {
		<-ctx.Done()
		return nil
	}
	reconnectTimer := time.NewTimer(storageCacheReconnectDelay)
	reconnectTimer.Stop()
	defer reconnectTimer.Stop()
	waitReconnect := func() bool {
		reconnectTimer.Reset(storageCacheReconnectDelay)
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
		client, selfID = r.redisPubSubState()
		if client == nil {
			<-ctx.Done()
			return nil
		}
		channel := StorageCacheInvalidationChannel()
		pubsub := client.Subscribe(ctx, channel)
		if _, err := pubsub.Receive(ctx); err != nil {
			_ = pubsub.Close()
			if ctx.Err() != nil {
				return nil
			}
			slog.Warn("storage cache invalidation subscribe failed", "channel", channel, "err", err)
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
				r.handleCacheInvalidationMessage(selfID, msg.Payload)
			}
		}
		_ = pubsub.Close()
		if ctx.Err() != nil {
			return nil
		}
		slog.Warn("storage cache invalidation pubsub disconnected; reconnecting", "channel", channel)
		if !waitReconnect() {
			return nil
		}
	}
}

func (r *Runtime) handleCacheInvalidationMessage(selfID, rawPayload string) {
	trimmed := strings.TrimSpace(rawPayload)
	if trimmed == "" {
		r.InvalidateLocal("*")
		return
	}
	var payload storageCacheInvalidationPayload
	if err := json.Unmarshal([]byte(trimmed), &payload); err == nil {
		if sender := strings.TrimSpace(payload.Sender); sender != "" && sender == selfID {
			return
		}
		r.InvalidateLocal(payload.UserID)
		return
	}
	r.InvalidateLocal(trimmed)
}
