package captcha

import (
	"context"

	"mfncanvas/internal/platform/kernel"
	verifications "mfncanvas/internal/shared/verifications"

	platformredis "mfncanvas/internal/platform/redis"
	"strings"
	"time"

	"github.com/mojocn/base64Captcha"
)

const ttl = 5 * time.Minute

type memoryAnswerStore struct {
	scene verifications.VerificationScene
}

func (memoryAnswerStore) Set(id string, value string) error {
	return nil
}

func (memoryAnswerStore) Get(id string, clear bool) string {
	return ""
}

func (memoryAnswerStore) Verify(id, answer string, clear bool) bool {
	return false
}

// newStringDriver 构造图形验证码驱动（每次生成独立实例，避免可变配置共享）。
func newStringDriver() *base64Captcha.DriverString {
	return &base64Captcha.DriverString{
		Height:          44,
		Width:           120,
		NoiseCount:      0,
		ShowLineOptions: base64Captcha.OptionShowHollowLine,
		Length:          4,
		Source:          "23456789ABCDEFGHJKLMNPQRSTUVWXYZ",
	}
}

// CreateContext 沿请求 ctx 生成图形验证码并在 Redis 保存 scene:answer。
func CreateContext(ctx context.Context, redisManager *platformredis.Manager, scene verifications.VerificationScene) (id string, image string, expiresIn int, err error) {
	ctx, cancel := boundedCaptchaContext(ctx)
	defer cancel()
	client, err := redisManager.Client()
	if err != nil {
		return "", "", 0, err
	}
	_ = client
	captcha := base64Captcha.NewCaptcha(newStringDriver(), memoryAnswerStore{})
	id, image, answer, err := captcha.Generate()
	if err != nil {
		return "", "", 0, err
	}
	value := string(scene) + ":" + strings.ToUpper(strings.TrimSpace(answer))
	if err := client.Set(ctx, platformredis.Key("captcha", id), value, ttl).Err(); err != nil {
		return "", "", 0, err
	}
	return id, image, int(ttl.Seconds()), nil
}

func boundedCaptchaContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		return kernel.BoundedContext(3 * time.Second)
	}
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, 3*time.Second)
}

var consumeCaptchaScript = `
local raw = redis.call("GET", KEYS[1])
if not raw then
	return ""
end
redis.call("DEL", KEYS[1])
return raw
`

// VerifyContext 沿请求 ctx 校验并一次性消耗图形验证码；失败也会失效，杜绝无限重试。
func VerifyContext(ctx context.Context, redisManager *platformredis.Manager, id string, scene verifications.VerificationScene, code string) bool {
	client, err := redisManager.Client()
	if err != nil {
		return false
	}
	ctx, cancel := boundedCaptchaContext(ctx)
	defer cancel()
	key := platformredis.Key("captcha", id)
	raw, err := client.Eval(ctx, consumeCaptchaScript, []string{key}).Text()
	if err != nil {
		return false
	}
	parts := strings.SplitN(raw, ":", 2)
	if len(parts) != 2 || parts[0] != string(scene) {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(parts[1]), strings.TrimSpace(code))
}
