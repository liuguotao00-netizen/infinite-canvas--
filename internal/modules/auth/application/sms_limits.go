package application

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	authsvc "mfncanvas/internal/modules/auth/service"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
	verifications "mfncanvas/internal/shared/verifications"
)

// assertSmsAllowed 只做黑名单静态校验；冷却与配额统一由 reserveSmsSend 原子抢占。
func assertSmsAllowed(settings settingsdto.SmsAuthSetting, phone string, ip string) error {
	if authsvc.InStringList(settings.PhoneBlacklist, phone) {
		return kernel.Forbidden("当前手机号无法发送验证码")
	}
	if authsvc.InStringList(settings.IPBlacklist, ip) {
		return kernel.Forbidden("当前网络无法发送验证码")
	}
	return nil
}

func smsLimitsFromSettings(settings settingsdto.SmsAuthSetting) authsvc.SmsLimits {
	positive := func(value int, fallback int) int {
		if value <= 0 {
			return fallback
		}
		return value
	}
	return authsvc.SmsLimits{
		Interval:  time.Duration(positive(settings.SendIntervalSeconds, 60)) * time.Second,
		PhoneHour: positive(settings.PhoneHourlyLimit, 5),
		PhoneDay:  positive(settings.PhoneDailyLimit, 10),
		IPHour:    positive(settings.IPHourlyLimit, 10),
		IPDay:     positive(settings.IPDailyLimit, 30),
		GlobalDay: positive(settings.GlobalDailyLimit, 3000),
	}
}

// reserveSmsSend 经 authsvc.ReserveSmsSend 原子抢占冷却与配额；被拒时记录风控事件并返回用户可见错误。
func reserveSmsSend(ctx context.Context, store *gorm.DB, redisManager *platformredis.Manager, settings settingsdto.SmsAuthSetting, scene verifications.VerificationScene, phone string, ip string, deviceID string) (authsvc.SmsReservation, error) {
	limits := smsLimitsFromSettings(settings)
	reservation, violation, err := authsvc.ReserveSmsSend(ctx, redisManager, scene, phone, ip, limits, time.Now())
	if err != nil {
		return authsvc.SmsReservation{}, err
	}
	switch violation {
	case authsvc.SmsLimitNone:
		return reservation, nil
	case authsvc.SmsLimitCooldown:
		return authsvc.SmsReservation{}, kernel.NewBusinessError(kernel.ReasonRateLimited, fmt.Sprintf("发送过于频繁，请 %d 秒后再试", int(limits.Interval.Seconds())))
	case authsvc.SmsLimitPhoneHour:
		authsvc.RecordRiskEventContext(ctx, store, "sms_phone_hour_limit", userssvc.MaskPhone(phone), ip, deviceID, string(scene), "手机号小时配额超限")
		return authsvc.SmsReservation{}, kernel.NewBusinessError(kernel.ReasonRateLimited, "发送次数过多，请稍后再试")
	case authsvc.SmsLimitPhoneDay:
		authsvc.RecordRiskEventContext(ctx, store, "sms_phone_day_limit", userssvc.MaskPhone(phone), ip, deviceID, string(scene), "手机号日配额超限")
		return authsvc.SmsReservation{}, kernel.NewBusinessError(kernel.ReasonRateLimited, "发送次数过多，请明天再试")
	case authsvc.SmsLimitGlobalDay:
		return authsvc.SmsReservation{}, kernel.NewBusinessError(kernel.ReasonRateLimited, "系统短信配额已满，请稍后再试")
	default:
		return authsvc.SmsReservation{}, kernel.NewBusinessError(kernel.ReasonRateLimited, "发送次数过多，请稍后再试")
	}
}
