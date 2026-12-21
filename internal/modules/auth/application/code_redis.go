package application

import (
	"context"
	"fmt"
	"mfncanvas/internal/platform/kernel"
	"time"

	authsvc "mfncanvas/internal/modules/auth/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	platformredis "mfncanvas/internal/platform/redis"
	verifications "mfncanvas/internal/shared/verifications"
)

// storeSmsCode 保存验证码哈希到 Redis（新发码会重置校验尝试与已验证窗口）。
func storeSmsCode(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, phone string, code string, ttl time.Duration) error {
	phone, err := authsvc.NormalizePhone(phone)
	if err != nil {
		return err
	}
	authsvc.RevokeSmsTicketsForPhoneContext(ctx, redisManager, scene, phone)
	client, err := redisManager.Client()
	if err != nil {
		return err
	}
	ctx, cancel := boundedApplicationContext(ctx)
	defer cancel()
	key := authsvc.SmsCodeRedisKey(scene, phone)
	code = authsvc.NormalizeSmsCode(code)
	pipe := client.Pipeline()
	pipe.HSet(ctx, key, map[string]any{
		authsvc.SmsFieldHash:     authsvc.SmsCodeHash(scene, phone, code),
		authsvc.SmsFieldAttempts: 0,
	})
	pipe.Expire(ctx, key, ttl)
	_, err = pipe.Exec(ctx)
	return err
}

// boundedApplicationContext 为请求链路继承取消信号并补 3 秒 Redis 操作超时。
func boundedApplicationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		return kernel.BoundedContext(3 * time.Second)
	}
	return context.WithTimeout(ctx, 3*time.Second)
}

func smsWrongCodeMessage(attempts int) error {
	remaining := 5 - attempts
	if remaining <= 0 {
		return settingssvc.SafeMessageError{Message: "验证码错误次数过多，请重新获取"}
	}
	return settingssvc.SafeMessageError{Message: fmt.Sprintf("验证码不正确，还可尝试 %d 次", remaining)}
}

// verifySmsCodeOneShot 一次性校验（短信登录等）：正确后立即删除。
func verifySmsCodeOneShot(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, phone string, code string) error {
	phone, err := authsvc.NormalizePhone(phone)
	if err != nil {
		return err
	}
	return consumeSmsCodeHash(ctx, redisManager, scene, phone, code)
}
