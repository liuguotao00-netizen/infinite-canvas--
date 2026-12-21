package service

import (
	"context"

	platformredis "mfncanvas/internal/platform/redis"
	"time"
)

// BumpSmsRateLimitContext 沿请求 ctx 累加短信发送配额。
func BumpSmsRateLimitContext(ctx context.Context, redisManager *platformredis.Manager, phone string, ip string) {
	client, err := redisManager.Client()
	if err != nil {
		return
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	hourPhone := platformredis.Key("sms:limit:phone", phone, "hour")
	dayPhone := platformredis.Key("sms:limit:phone", phone, "day")
	hourIP := platformredis.Key("sms:limit:ip", ip, "hour")
	dayIP := platformredis.Key("sms:limit:ip", ip, "day")
	dayGlobal := platformredis.Key("sms:limit:global", "day")
	pipe := client.Pipeline()
	pipe.Incr(ctx, hourPhone)
	pipe.Expire(ctx, hourPhone, time.Hour)
	pipe.Incr(ctx, dayPhone)
	pipe.Expire(ctx, dayPhone, 24*time.Hour)
	pipe.Incr(ctx, hourIP)
	pipe.Expire(ctx, hourIP, time.Hour)
	pipe.Incr(ctx, dayIP)
	pipe.Expire(ctx, dayIP, 24*time.Hour)
	pipe.Incr(ctx, dayGlobal)
	pipe.Expire(ctx, dayGlobal, 24*time.Hour)
	_, _ = pipe.Exec(ctx)
}
