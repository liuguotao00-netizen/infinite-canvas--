package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const (
	smsFieldHash     = "hash"
	smsFieldAttempts = "attempts"
)

func smsCodeRedisKey(scene model.VerificationScene, phone string) string {
	return repository.RedisKey("sms:code", string(scene), phone)
}

// normalizeSmsCode 去掉空格与全角数字，仅保留 6 位阿拉伯数字。
func normalizeSmsCode(code string) string {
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

// storeSmsCode 保存验证码哈希到 Redis（新发码会重置校验尝试与已验证窗口）。
func storeSmsCode(scene model.VerificationScene, phone string, code string, ttl time.Duration) error {
	phone, err := NormalizePhone(phone)
	if err != nil {
		return err
	}
	revokeSmsTicketsForPhone(scene, phone)
	client, err := repository.Redis()
	if err != nil {
		return err
	}
	ctx := context.Background()
	key := smsCodeRedisKey(scene, phone)
	code = normalizeSmsCode(code)
	pipe := client.Pipeline()
	pipe.HSet(ctx, key, map[string]any{
		smsFieldHash:     smsCodeHash(scene, phone, code),
		smsFieldAttempts: 0,
	})
	pipe.Expire(ctx, key, ttl)
	_, err = pipe.Exec(ctx)
	return err
}

func smsCodeKeyMissing(err error) bool {
	return err != nil && strings.Contains(err.Error(), "redis: nil")
}

func smsTooManyAttempts(attempts int) bool {
	return attempts >= 5
}

func smsWrongCodeMessage(attempts int) error {
	remaining := 5 - attempts
	if remaining <= 0 {
		return safeMessageError{message: "验证码错误次数过多，请重新获取"}
	}
	return safeMessageError{message: fmt.Sprintf("验证码不正确，还可尝试 %d 次", remaining)}
}

// verifySmsCodeOneShot 一次性校验（短信登录等）：正确后立即删除。
func verifySmsCodeOneShot(scene model.VerificationScene, phone string, code string) error {
	phone, err := NormalizePhone(phone)
	if err != nil {
		return err
	}
	return consumeSmsCodeHash(scene, phone, code)
}

func smsCodeTTLSeconds(auth model.SmsAuthSetting) time.Duration {
	ttl := auth.CodeTTLSeconds
	if ttl <= 0 {
		ttl = 300
	}
	return time.Duration(ttl) * time.Second
}

func smsCooldownKey(scene model.VerificationScene, phone string) string {
	return repository.RedisKey("sms:cooldown", string(scene), phone)
}

func setSmsCooldown(scene model.VerificationScene, phone string, interval time.Duration) error {
	client, err := repository.Redis()
	if err != nil {
		return err
	}
	return client.Set(context.Background(), smsCooldownKey(scene, phone), "1", interval).Err()
}

func hasSmsCooldown(scene model.VerificationScene, phone string) bool {
	client, err := repository.Redis()
	if err != nil {
		return false
	}
	n, err := client.Exists(context.Background(), smsCooldownKey(scene, phone)).Result()
	return err == nil && n > 0
}
