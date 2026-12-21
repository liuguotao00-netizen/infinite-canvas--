package service

import (
	"context"

	verifications "mfncanvas/internal/shared/verifications"

	platformredis "mfncanvas/internal/platform/redis"
)

// CaptchaVerifyContext 沿请求 ctx 校验图形验证码。
func CaptchaVerifyContext(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene, id string, code string) bool {
	return VerifyCaptchaContext(ctx, redisManager, scene, id, code)
}
