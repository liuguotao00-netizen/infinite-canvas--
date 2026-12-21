package service

import (
	"context"

	settingsdto "mfncanvas/internal/modules/settings/dto"

	verifications "mfncanvas/internal/shared/verifications"

	platformredis "mfncanvas/internal/platform/redis"
	"strings"
	"time"
)

const (
	SmsFieldHash     = "hash"
	SmsFieldAttempts = "attempts"
)

func SmsCodeRedisKey(scene verifications.VerificationScene, phone string) string {
	return platformredis.Key("sms:code", string(scene), phone)
}

// normalizeSmsCode 去掉空格与全角数字，仅保留 6 位阿拉伯数字。
func NormalizeSmsCode(code string) string {
	code = strings.TrimSpace(code)
	var b strings.Builder
	for _, r := range code {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= '０' && r <= '９':
			b.WriteRune(r - '０' + '0')
		}
	}
	return b.String()
}

func SmsCodeTTLSeconds(auth settingsdto.SmsAuthSetting) time.Duration {
	ttl := auth.CodeTTLSeconds
	if ttl <= 0 {
		ttl = 300
	}
	return time.Duration(ttl) * time.Second
}

func smsCooldownKey(scene verifications.VerificationScene, phone string) string {
	return platformredis.Key("sms:cooldown", string(scene), phone)
}

// SetSmsCooldownContext 沿请求 ctx 设置短信冷却键。
func SetSmsCooldownContext(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, phone string, interval time.Duration) error {
	client, err := redisManager.Client()
	if err != nil {
		return err
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	return client.Set(ctx, smsCooldownKey(scene, phone), "1", interval).Err()
}

// HasSmsCooldownContext 沿请求 ctx 查询短信冷却状态。
func HasSmsCooldownContext(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, phone string) bool {
	client, err := redisManager.Client()
	if err != nil {
		return false
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	n, err := client.Exists(ctx, smsCooldownKey(scene, phone)).Result()
	return err == nil && n > 0
}
