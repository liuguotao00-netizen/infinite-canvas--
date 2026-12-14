package sms

import (
	"context"
	"encoding/json"
	"log"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
	"github.com/redis/go-redis/v9"
)

// StartWorker 启动短信发送 worker。
func StartWorker() {
	go func() {
		for {
			if err := consumeOnce(); err != nil {
				time.Sleep(time.Second)
			}
		}
	}()
	go retryScanner()
}

func queueKey() string {
	return repository.RedisKey("sms", "queue")
}

func retryKey() string {
	return repository.RedisKey("sms", "queue", "retry")
}

// Enqueue 将发送任务压入队列。
func Enqueue(payload QueuePayload) error {
	client, err := repository.Redis()
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(payload)
	return client.LPush(context.Background(), queueKey(), raw).Err()
}

func consumeOnce() error {
	client, err := repository.Redis()
	if err != nil {
		return err
	}
	ctx := context.Background()
	result, err := client.BRPop(ctx, time.Second*5, queueKey()).Result()
	if err != nil || len(result) < 2 {
		return err
	}
	var payload QueuePayload
	if err := json.Unmarshal([]byte(result[1]), &payload); err != nil {
		return err
	}
	processPayload(payload, false)
	return nil
}

func retryScanner() {
	ticker := time.NewTicker(5 * time.Second)
	for range ticker.C {
		client, err := repository.Redis()
		if err != nil {
			continue
		}
		ctx := context.Background()
		now := strconv.FormatInt(time.Now().Unix(), 10)
		items, err := client.ZRangeByScore(ctx, retryKey(), &redis.ZRangeBy{Min: "0", Max: now}).Result()
		if err != nil {
			continue
		}
		for _, raw := range items {
			var payload QueuePayload
			if json.Unmarshal([]byte(raw), &payload) != nil {
				continue
			}
			_ = client.ZRem(ctx, retryKey(), raw).Err()
			processPayload(payload, true)
		}
	}
}

func processPayload(payload QueuePayload, fromRetry bool) {
	settings, err := repository.GetSettings()
	if err != nil {
		return
	}
	auth := settings.Private.Auth.Sms
	provider := payload.Provider
	if provider == "" {
		provider = auth.Provider
	}
	vendor := pickVendor(auth, provider)
	templateID := vendor.Templates.TemplateID(model.VerificationScene(payload.Scene))
	if templateID == "" {
		markFailed(payload.RequestID, provider, "missing_template", "短信模板未配置", 0)
		return
	}
	latency, err := Send(provider, vendor, payload.Phone, templateID, payload.Code)
	if err == nil {
		_ = repository.UpdateSmsSendRecord(payload.RequestID, map[string]any{
			"status":        model.SmsSendStatusSent,
			"provider":      provider,
			"template_id":   templateID,
			"latency_ms":    latency,
			"last_error":    "",
			"last_error_code": "",
			"updated_at":    time.Now().Format(time.RFC3339),
		})
		return
	}
	markFailed(payload.RequestID, provider, "send_failed", err.Error(), latency)
	record, ok, _ := repository.GetSmsSendRecordByRequestID(payload.RequestID)
	if !ok {
		return
	}
	if record.Attempts >= 3 {
		return
	}
	next := time.Now().Add(time.Duration(record.Attempts+1) * 10 * time.Second)
	raw, _ := json.Marshal(payload)
	client, _ := repository.Redis()
	if client != nil {
		_ = client.ZAdd(context.Background(), retryKey(), redis.Z{Score: float64(next.Unix()), Member: string(raw)}).Err()
	}
	_ = repository.UpdateSmsSendRecord(payload.RequestID, map[string]any{
		"attempts": record.Attempts + 1,
		"updated_at": time.Now().Format(time.RFC3339),
	})
	if !fromRetry {
		log.Printf("sms send retry scheduled requestId=%s attempts=%d", payload.RequestID, record.Attempts+1)
	}
}

func pickVendor(auth model.SmsAuthSetting, provider string) model.SmsVendorSetting {
	switch strings.ToLower(provider) {
	case "tencent":
		return auth.Tencent
	default:
		return auth.Aliyun
	}
}

func markFailed(requestID string, provider string, code string, message string, latency int64) {
	_ = repository.UpdateSmsSendRecord(requestID, map[string]any{
		"status":          model.SmsSendStatusFailed,
		"provider":        provider,
		"last_error_code": code,
		"last_error":      message,
		"latency_ms":      latency,
		"updated_at":      time.Now().Format(time.RFC3339),
	})
}