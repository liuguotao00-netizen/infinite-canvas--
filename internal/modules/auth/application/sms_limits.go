package application

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	authsvc "mfncanvas/internal/modules/auth/service"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingssvc "mfncanvas/internal/modules/settings/service"
	userssvc "mfncanvas/internal/modules/users/service"
	platformredis "mfncanvas/internal/platform/redis"
	verifications "mfncanvas/internal/shared/verifications"
)

func assertSmsRateLimit(ctx context.Context, store *gorm.DB, redisManager *platformredis.Manager, settings settingsdto.SmsAuthSetting, scene verifications.VerificationScene, phone string, ip string, deviceID string) error {
	if authsvc.InStringList(settings.PhoneBlacklist, phone) {
		return settingssvc.SafeMessageError{Message: "当前手机号无法发送验证码"}
	}
	if authsvc.InStringList(settings.IPBlacklist, ip) {
		return settingssvc.SafeMessageError{Message: "当前网络无法发送验证码"}
	}
	if authsvc.HasSmsCooldownContext(ctx, redisManager, scene, phone) {
		interval := time.Duration(settings.SendIntervalSeconds) * time.Second
		if interval <= 0 {
			interval = 60 * time.Second
		}
		return settingssvc.SafeMessageError{Message: fmt.Sprintf("发送过于频繁，请 %d 秒后再试", int(interval.Seconds()))}
	}
	client, err := redisManager.Client()
	if err != nil {
		return err
	}
	ctx, cancel := boundedApplicationContext(ctx)
	defer cancel()
	hourPhone := platformredis.Key("sms:limit:phone", phone, "hour")
	dayPhone := platformredis.Key("sms:limit:phone", phone, "day")
	hourIP := platformredis.Key("sms:limit:ip", ip, "hour")
	dayIP := platformredis.Key("sms:limit:ip", ip, "day")
	dayGlobal := platformredis.Key("sms:limit:global", "day")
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
		authsvc.RecordRiskEventContext(ctx, store, "sms_phone_hour_limit", userssvc.MaskPhone(phone), ip, deviceID, string(scene), "手机号小时配额超限")
		return settingssvc.SafeMessageError{Message: "发送次数过多，请稍后再试"}
	}
	if n, _ := client.Get(ctx, dayPhone).Int(); n >= phoneDayLimit {
		authsvc.RecordRiskEventContext(ctx, store, "sms_phone_day_limit", userssvc.MaskPhone(phone), ip, deviceID, string(scene), "手机号日配额超限")
		return settingssvc.SafeMessageError{Message: "发送次数过多，请明天再试"}
	}
	if n, _ := client.Get(ctx, hourIP).Int(); n >= ipHourLimit {
		return settingssvc.SafeMessageError{Message: "发送次数过多，请稍后再试"}
	}
	if n, _ := client.Get(ctx, dayIP).Int(); n >= ipDayLimit {
		return settingssvc.SafeMessageError{Message: "发送次数过多，请稍后再试"}
	}
	if n, _ := client.Get(ctx, dayGlobal).Int(); n >= globalDayLimit {
		return settingssvc.SafeMessageError{Message: "系统短信配额已满，请稍后再试"}
	}
	return nil
}
