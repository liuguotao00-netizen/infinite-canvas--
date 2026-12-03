package service

import (
	"context"
	"time"

	"mfncanvas/model"
	"mfncanvas/repository"
)

func smsCodeRedisKey(scene model.VerificationScene, phone string) string {
	return repository.RedisKey("sms:code", string(scene), phone)
}

// storeSmsCode 保存验证码哈希到 Redis。
func storeSmsCode(scene model.VerificationScene, phone string, code string, ttl time.Duration) error {
	client, err := repository.Redis()
	if err != nil {
		return err
	}
	ctx := context.Background()
	key := smsCodeRedisKey(scene, phone)
	pipe := client.Pipeline()
	pipe.HSet(ctx, key, map[string]any{
		"hash":     smsCodeHash(scene, phone, code),
		"attempts": 0,
	})
	pipe.Expire(ctx, key, ttl)
	_, err = pipe.Exec(ctx)
	return err
}

// verifySmsCode 校验验证码。
func verifySmsCode(scene model.VerificationScene, phone string, code string) error {
	client, err := repository.Redis()
	if err != nil {
		return err
	}
	ctx := context.Background()
	key := smsCodeRedisKey(scene, phone)
	hash, err := client.HGet(ctx, key, "hash").Result()
	if err != nil {
		return safeMessageError{message: "验证码错误或已过期"}
	}
	attempts, _ := client.HGet(ctx, key, "attempts").Int()
	if attempts >= 5 {
		_ = client.Del(ctx, key).Err()
		return safeMessageError{message: "验证码错误或已过期"}
	}
	if hash != smsCodeHash(scene, phone, code) {
		attempts++
		_ = client.HSet(ctx, key, "attempts", attempts).Err()
		if attempts >= 5 {
			_ = client.Del(ctx, key).Err()
		}
		return safeMessageError{message: "验证码错误或已过期"}
	}
	_ = client.Del(ctx, key).Err()
	return nil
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