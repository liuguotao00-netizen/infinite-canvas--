package sms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	authdto "mfncanvas/internal/modules/auth/dto"
	authrepository "mfncanvas/internal/modules/auth/repository"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsservice "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/outbound"
	platformredis "mfncanvas/internal/platform/redis"
	verifications "mfncanvas/internal/shared/verifications"

	"github.com/redis/go-redis/v9"
	gorm "gorm.io/gorm"
)

const (
	smsWorkerPanicBackoff  = time.Second
	smsRetryBatchLimit     = 100
	smsRetryRequeueTimeout = 2 * time.Second
)

// claimRetryBatchScript 在单条 Redis Lua 脚本内原子完成到期重试任务查询与移除，
// 保证多实例并发扫描时每条重试短信有且仅有单一实例抢占消费。
var claimRetryBatchScript = redis.NewScript(`
local items = redis.call('ZRANGEBYSCORE', KEYS[1], '0', ARGV[1], 'LIMIT', 0, tonumber(ARGV[2]))
if #items > 0 then redis.call('ZREM', KEYS[1], unpack(items)) end
return items
`)

// RunWorker 运行短信发送消费者与重试扫描器，ctx 取消后等待两个循环退出；
// 子循环发生 panic 时捕获恢复并按退避自动重启直至 ctx.Done()。
func RunWorker(store *gorm.DB, redisManager *platformredis.Manager, pool *outbound.Pool, ctx context.Context) error {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		runSMSWorkerLoop(ctx, smsWorkerPanicBackoff, func() {
			consumeLoop(store, redisManager, pool, ctx)
		})
	}()
	go func() {
		defer wg.Done()
		runSMSWorkerLoop(ctx, smsWorkerPanicBackoff, func() {
			retryScanner(store, redisManager, pool, ctx)
		})
	}()
	wg.Wait()
	return nil
}

func runSMSWorkerLoop(ctx context.Context, backoff time.Duration, loop func()) {
	if backoff <= 0 {
		backoff = smsWorkerPanicBackoff
	}
	for ctx.Err() == nil {
		panicked := false
		func() {
			defer observability.RecoverGoroutine("sms_worker", func(any) {
				panicked = true
			})
			loop()
		}()
		if !panicked || ctx.Err() != nil {
			return
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func consumeLoop(store *gorm.DB, redisManager *platformredis.Manager, pool *outbound.Pool, ctx context.Context) {
	retryTimer := time.NewTimer(time.Second)
	retryTimer.Stop()
	defer retryTimer.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if err := consumeOnce(store, redisManager, pool, ctx); err != nil {
			retryTimer.Reset(time.Second)
			select {
			case <-ctx.Done():
				return
			case <-retryTimer.C:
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

func consumeOnce(store *gorm.DB, redisManager *platformredis.Manager, pool *outbound.Pool, ctx context.Context) error {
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
	processPayload(ctx, store, redisManager, pool, payload, false)
	return nil
}

func retryScanner(store *gorm.DB, redisManager *platformredis.Manager, pool *outbound.Pool, ctx context.Context) {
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
			_ = scanDueRetriesOnce(ctx, client, retryKey(), time.Now().Unix(), smsRetryBatchLimit, func(callCtx context.Context, payload QueuePayload) {
				processPayload(callCtx, store, redisManager, pool, payload, true)
			})
		}
	}
}

// claimRetryBatch 原子弹出截止 nowUnix（含）前最多 limit 条到期短信重试任务。
func claimRetryBatch(ctx context.Context, client *redis.Client, key string, nowUnix int64, limit int) ([]string, error) {
	if limit <= 0 {
		limit = smsRetryBatchLimit
	}
	items, err := claimRetryBatchScript.Run(ctx, client, []string{key}, strconv.FormatInt(nowUnix, 10), limit).StringSlice()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	return items, err
}

// requeueRetryItems 在 worker 关停退出时将已原子弹出但尚未处理的任务回写至重试集合，避免丢失。
func requeueRetryItems(client *redis.Client, key string, score float64, items []string) error {
	if client == nil || len(items) == 0 {
		return nil
	}
	members := make([]redis.Z, 0, len(items))
	for _, raw := range items {
		members = append(members, redis.Z{Score: score, Member: raw})
	}
	requeueCtx, cancel := kernel.BoundedContext(smsRetryRequeueTimeout)
	defer cancel()
	if err := client.ZAdd(requeueCtx, key, members...).Err(); err != nil {
		slog.Warn("短信重试退出回写失败，任务将在上游超时或人工排查后处理", "count", len(members), "error", err)
		return err
	}
	return nil
}

// scanDueRetriesOnce 按批次原子抢占并消费所有到期短信重试任务；
// 若中途收到 ctx 取消信号，立即将本批次剩余未处理任务写回 retry zset，绝不静默丢弃。
func scanDueRetriesOnce(ctx context.Context, client *redis.Client, key string, nowUnix int64, limit int, handle func(context.Context, QueuePayload)) error {
	if client == nil {
		return nil
	}
	if limit <= 0 {
		limit = smsRetryBatchLimit
	}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		items, err := claimRetryBatch(ctx, client, key, nowUnix, limit)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		for idx, raw := range items {
			if ctx.Err() != nil {
				_ = requeueRetryItems(client, key, float64(nowUnix), items[idx:])
				return ctx.Err()
			}
			var payload QueuePayload
			if json.Unmarshal([]byte(raw), &payload) != nil {
				continue
			}
			handle(ctx, payload)
		}
		if len(items) < limit {
			return nil
		}
	}
}

func processPayload(ctx context.Context, store *gorm.DB, redisManager *platformredis.Manager, pool *outbound.Pool, payload QueuePayload, fromRetry bool) {
	auth, err := settingsservice.SMSConfig(store)
	if err != nil {
		return
	}

	provider := payload.Provider
	if provider == "" {
		provider = auth.Provider
	}
	vendor := pickVendor(auth, provider)
	templateID := vendor.Templates.TemplateID(verifications.VerificationScene(payload.Scene).TemplateScene())
	if templateID == "" {
		markFailed(store, payload.RequestID, provider, "missing_template", "短信模板未配置", 0)
		return
	}
	latency, err := SendContext(ctx, pool, provider, vendor, payload.Phone, templateID, payload.Code)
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
