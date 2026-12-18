package service

import (
	"context"
	"fmt"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func assertSmsRateLimit(settings model.SmsAuthSetting, scene model.VerificationScene, phone string, ip string, deviceID string) error {
	if inStringList(settings.PhoneBlacklist, phone) {
		return safeMessageError{message: "当前手机号无法发送验证码"}
	}
	if inStringList(settings.IPBlacklist, ip) {
		return safeMessageError{message: "当前网络无法发送验证码"}
	}
	if hasSmsCooldown(scene, phone) {
		interval := time.Duration(settings.SendIntervalSeconds) * time.Second
		if interval <= 0 {
			interval = 60 * time.Second
		}
		return safeMessageError{message: fmt.Sprintf("发送过于频繁，请 %d 秒后再试", int(interval.Seconds()))}
	}
	client, err := repository.Redis()
	if err != nil {
		return err
	}
	ctx := context.Background()
	hourPhone := repository.RedisKey("sms:limit:phone", phone, "hour")
	dayPhone := repository.RedisKey("sms:limit:phone", phone, "day")
	hourIP := repository.RedisKey("sms:limit:ip", ip, "hour")
	dayIP := repository.RedisKey("sms:limit:ip", ip, "day")
	dayGlobal := repository.RedisKey("sms:limit:global", "day")
	phoneHourLimit := settings.PhoneHourlyLimit
	if phoneHourLimit <= 0 {
		phoneHourLimit = 5
	}
	phoneDayLimit := settings.PhoneDailyLimit
	if phoneDayLimit <= 0 {
		phoneDayLimit = 10
	}
	ipHourLimit := settings.IPHourlyLimit
	if ipHourLimit <= 0 {
		ipHourLimit = 10
	}
	ipDayLimit := settings.IPDailyLimit
	if ipDayLimit <= 0 {
		ipDayLimit = 30
	}
	globalDayLimit := settings.GlobalDailyLimit
	if globalDayLimit <= 0 {
		globalDayLimit = 3000
	}
	if n, _ := client.Get(ctx, hourPhone).Int(); n >= phoneHourLimit {
		recordRiskEvent("sms_phone_hour_limit", model.MaskPhone(phone), ip, deviceID, string(scene), "手机号小时配额超限")
		return safeMessageError{message: "发送次数过多，请稍后再试"}
	}
	if n, _ := client.Get(ctx, dayPhone).Int(); n >= phoneDayLimit {
		recordRiskEvent("sms_phone_day_limit", model.MaskPhone(phone), ip, deviceID, string(scene), "手机号日配额超限")
		return safeMessageError{message: "发送次数过多，请明天再试"}
	}
	if n, _ := client.Get(ctx, hourIP).Int(); n >= ipHourLimit {
		return safeMessageError{message: "发送次数过多，请稍后再试"}
	}
	if n, _ := client.Get(ctx, dayIP).Int(); n >= ipDayLimit {
		return safeMessageError{message: "发送次数过多，请稍后再试"}
	}
	if n, _ := client.Get(ctx, dayGlobal).Int(); n >= globalDayLimit {
		return safeMessageError{message: "系统短信配额已满，请稍后再试"}
	}
	return nil
}

func bumpSmsRateLimit(phone string, ip string) {
	client, err := repository.Redis()
	if err != nil {
		return
	}
	ctx := context.Background()
	hourPhone := repository.RedisKey("sms:limit:phone", phone, "hour")
	dayPhone := repository.RedisKey("sms:limit:phone", phone, "day")
	hourIP := repository.RedisKey("sms:limit:ip", ip, "hour")
	dayIP := repository.RedisKey("sms:limit:ip", ip, "day")
	dayGlobal := repository.RedisKey("sms:limit:global", "day")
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
