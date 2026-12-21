package sms

import (
	"fmt"
	"log/slog"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/platform/kernel"

	settingsservice "mfncanvas/internal/modules/settings/service"

	gorm "gorm.io/gorm"

	authrepository "mfncanvas/internal/modules/auth/repository"

	authdto "mfncanvas/internal/modules/auth/dto"

	"context"
	"encoding/json"

	verifications "mfncanvas/internal/shared/verifications"

	platformredis "mfncanvas/internal/platform/redis"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// RunWorker 运行短信发送消费者与重试扫描器，ctx 取消后等待两个循环退出。
func RunWorker(store *gorm.DB, redisManager *platformredis.Manager, ctx context.Context) error {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		consumeLoop(store, redisManager, ctx)
	}()
	go func() {
		defer wg.Done()
		retryScanner(store, redisManager, ctx)
	}()
	wg.Wait()
	return nil
}

func consumeLoop(store *gorm.DB, redisManager *platformredis.Manager, ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		if err := consumeOnce(store, redisManager, ctx); err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}
}

func queueKey() string {
	return platformredis.Key("sms", "queue")
}

func retryKey() string {
	return platformredis.Key("sms", "queue", "retry")
}

// EnqueueContext 沿请求 ctx 将发送任务压入队列。
func EnqueueContext(ctx context.Context, redisManager *platformredis.Manager, payload QueuePayload) error {
	client, err := redisManager.Client()
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(payload)
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = kernel.BoundedContext(3 * time.Second)
		defer cancel()
	} else if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
	}
	return client.LPush(ctx, queueKey(), raw).Err()
}

func consumeOnce(store *gorm.DB, redisManager *platformredis.Manager, ctx context.Context) error {
	client, err := redisManager.Client()
	if err != nil {
		return err
	}
	result, err := client.BRPop(ctx, time.Second*5, queueKey()).Result()
	if err != nil || len(result) < 2 {
		return err
	}
	var payload QueuePayload
	if err := json.Unmarshal([]byte(result[1]), &payload); err != nil {
		return err
	}
	processPayload(ctx, store, redisManager, payload, false)
	return nil
}

func retryScanner(store *gorm.DB, redisManager *platformredis.Manager, ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			client, err := redisManager.Client()
			if err != nil {
				continue
			}
			now := strconv.FormatInt(time.Now().Unix(), 10)
			items, err := client.ZRangeByScore(ctx, retryKey(), &redis.ZRangeBy{Min: "0", Max: now}).Result()
			if err != nil {
				continue
			}
			for _, raw := range items {
				if ctx.Err() != nil {
					return
				}
				var payload QueuePayload
				if json.Unmarshal([]byte(raw), &payload) != nil {
					continue
				}
				_ = client.ZRem(ctx, retryKey(), raw).Err()
				processPayload(ctx, store, redisManager, payload, true)
			}
		}
	}
}

func processPayload(ctx context.Context, store *gorm.DB, redisManager *platformredis.Manager, payload QueuePayload, fromRetry bool) {
	auth, err := settingsservice.SMSConfig(store)
	if err != nil {
		return
	}

	provider := payload.Provider
	if provider == "" {
		provider = auth.Provider
	}
	vendor := pickVendor(auth, provider)
	templateID := vendor.Templates.TemplateID(verifications.VerificationScene(payload.Scene))
	if templateID == "" {
		markFailed(store, payload.RequestID, provider, "missing_template", "短信模板未配置", 0)
		return
	}
	latency, err := SendContext(ctx, provider, vendor, payload.Phone, templateID, payload.Code)
	if err == nil {
		_ = authrepository.NewStore(store).UpdateSmsSendRecord(payload.RequestID, map[string]any{
			"status":          authdto.SmsSendStatusSent,
			"provider":        provider,
			"template_id":     templateID,
			"latency_ms":      latency,
			"last_error":      "",
			"last_error_code": "",
			"updated_at":      time.Now().Format(time.RFC3339),
		})
		return
	}
	markFailed(store, payload.RequestID, provider, "send_failed", err.Error(), latency)
	record, ok, _ := authrepository.NewStore(store).GetSmsSendRecordByRequestID(payload.RequestID)
	if !ok {
		return
	}
	if record.Attempts >= 3 {
		return
	}
	next := time.Now().Add(time.Duration(record.Attempts+1) * 10 * time.Second)
	raw, _ := json.Marshal(payload)
	client, _ := redisManager.Client()
	if client != nil {
		retryCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		if ctx.Err() != nil {
			// worker 正在退出：不把重试写回 Redis，避免取消后仍产生副作用。
			cancel()
			return
		}
		_ = client.ZAdd(retryCtx, retryKey(), redis.Z{Score: float64(next.Unix()), Member: string(raw)}).Err()
		cancel()
	}
	_ = authrepository.NewStore(store).UpdateSmsSendRecord(payload.RequestID, map[string]any{
		"attempts":   record.Attempts + 1,
		"updated_at": time.Now().Format(time.RFC3339),
	})
	if !fromRetry {
		slog.Warn(fmt.Sprintf("sms send retry scheduled requestId=%s attempts=%d", payload.RequestID, record.Attempts+1))
	}
}

func pickVendor(auth settingsdto.SmsAuthSetting, provider string) settingsdto.SmsVendorSetting {
	switch strings.ToLower(provider) {
	case "tencent":
		return auth.Tencent
	default:
		return auth.Aliyun
	}
}

func markFailed(store *gorm.DB, requestID string, provider string, code string, message string, latency int64) {
	_ = authrepository.NewStore(store).UpdateSmsSendRecord(requestID, map[string]any{
		"status":          authdto.SmsSendStatusFailed,
		"provider":        provider,
		"last_error_code": code,
		"last_error":      message,
		"latency_ms":      latency,
		"updated_at":      time.Now().Format(time.RFC3339),
	})
}
