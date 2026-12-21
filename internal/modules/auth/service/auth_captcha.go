package service

import (
	"context"

	verifications "mfncanvas/internal/shared/verifications"

	"mfncanvas/internal/modules/auth/service/captcha"
	platformredis "mfncanvas/internal/platform/redis"
)

// CreateCaptchaContext 沿请求 ctx 生成图形验证码。
func CreateCaptchaContext(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene) (id string, image string, expiresIn int, err error) {
	return captcha.CreateContext(ctx, redisManager, scene)
}

// VerifyCaptchaContext 沿请求 ctx 校验图形验证码。
func VerifyCaptchaContext(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, id string, code string) bool {
	return captcha.VerifyContext(ctx, redisManager, id, scene, code)
}
