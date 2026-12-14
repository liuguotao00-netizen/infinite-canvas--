package captcha

import (
	"context"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
	"github.com/mojocn/base64Captcha"
)

const ttl = 5 * time.Minute

type memoryAnswerStore struct {
	scene model.VerificationScene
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

var stringDriver = base64Captcha.DriverString{
	Height:          44,
	Width:           120,
	NoiseCount:      0,
	ShowLineOptions: base64Captcha.OptionShowHollowLine,
	Length:          4,
	Source:          "23456789ABCDEFGHJKLMNPQRSTUVWXYZ",
}

// Create 生成图形验证码，Redis 中保存 scene:answer。
func Create(scene model.VerificationScene) (id string, image string, expiresIn int, err error) {
	client, err := repository.Redis()
	if err != nil {
		return "", "", 0, err
	}
	_ = client
	captcha := base64Captcha.NewCaptcha(&stringDriver, memoryAnswerStore{})
	id, image, answer, err := captcha.Generate()
	if err != nil {
		return "", "", 0, err
	}
	value := string(scene) + ":" + strings.ToUpper(strings.TrimSpace(answer))
	if err := client.Set(context.Background(), repository.RedisKey("captcha", id), value, ttl).Err(); err != nil {
		return "", "", 0, err
	}
	return id, image, int(ttl.Seconds()), nil
}

// Verify 校验图形验证码。
func Verify(id string, scene model.VerificationScene, code string) bool {
	client, err := repository.Redis()
	if err != nil {
		return false
	}
	ctx := context.Background()
	key := repository.RedisKey("captcha", id)
	raw, err := client.Get(ctx, key).Result()
	if err != nil {
		return false
	}
	parts := strings.SplitN(raw, ":", 2)
	if len(parts) != 2 || parts[0] != string(scene) {
		return false
	}
	ok := strings.EqualFold(strings.TrimSpace(parts[1]), strings.TrimSpace(code))
	if ok {
		_ = client.Del(ctx, key).Err()
	}
	return ok
}