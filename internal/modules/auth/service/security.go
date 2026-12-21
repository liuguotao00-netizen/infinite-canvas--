package service

import (
	"context"

	kernel "mfncanvas/internal/platform/kernel"

	authrepository "mfncanvas/internal/modules/auth/repository"

	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"

	gorm "gorm.io/gorm"

	authdto "mfncanvas/internal/modules/auth/dto"
	"mfncanvas/internal/platform/config"

	verifications "mfncanvas/internal/shared/verifications"

	platformredis "mfncanvas/internal/platform/redis"
	"regexp"
	"strings"
	"sync"
	"time"
)

var dummyPasswordHash = sync.OnceValue(func() string {
	hash, err := HashPassword("mfncanvas-timing-equalizer-not-a-real-password")
	if err != nil {
		return ""
	}
	return hash
})

// EqualizePasswordFailure 对不存在账号执行等价 bcrypt 成本，降低登录/重置的用户枚举时间侧信道。
func EqualizePasswordFailure(password string) {
	if hash := dummyPasswordHash(); hash != "" {
		_ = CompareBcrypt(hash, password)
	}
}

var MainlandPhonePattern = regexp.MustCompile(`^1[3-9]\d{9}$`)

func SessionMetaFromRequest(ip string, userAgent string, deviceID string, deviceName string) SessionMeta {
	return SessionMeta{
		IP:         strings.TrimSpace(ip),
		UserAgent:  userAgent,
		DeviceID:   strings.TrimSpace(deviceID),
		DeviceName: strings.TrimSpace(deviceName),
	}
}

// RecordLoginLogContext 沿请求/worker ctx 写入登录日志。
func RecordLoginLogContext(ctx context.Context, store *gorm.DB, userID string, username string, method string, result string, reason string, meta SessionMeta) {
	_ = authrepository.NewStore(store.WithContext(ctx)).SaveLoginLog(authdto.LoginLog{
		ID:        kernel.PrefixedID("loginlog"),
		UserID:    userID,
		Username:  username,
		Method:    method,
		Result:    result,
		Reason:    reason,
		IP:        meta.IP,
		UserAgent: Truncate(meta.UserAgent, 512),
		CreatedAt: kernel.Now(),
	})
}

// RecordRiskEventContext 沿请求/worker ctx 写入风控事件。
func RecordRiskEventContext(ctx context.Context, store *gorm.DB, eventType string, phoneMasked string, ip string, deviceID string, scene string, detail string) {
	_ = authrepository.NewStore(store.WithContext(ctx)).SaveRiskEvent(authdto.RiskEvent{
		ID:          kernel.PrefixedID("risk"),
		Type:        eventType,
		PhoneMasked: phoneMasked,
		IP:          ip,
		DeviceID:    deviceID,
		Scene:       scene,
		Detail:      detail,
		CreatedAt:   kernel.Now(),
	})
}

// LoginLockedContext 沿请求 ctx 查询登录失败锁定状态。
func LoginLockedContext(ctx context.Context, redisManager *platformredis.Manager, username string, ip string) (bool, string) {
	client, err := redisManager.Client()
	if err != nil {
		return false, ""
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	userKey := platformredis.Key("login:fail:user", username)
	ipKey := platformredis.Key("login:fail:ip", ip)
	userFails, _ := client.Get(ctx, userKey).Int()
	ipFails, _ := client.Get(ctx, ipKey).Int()
	if userFails >= 5 {
		return true, "账号登录失败次数过多，请 15 分钟后再试"
	}
	if ipFails >= 20 {
		return true, "登录失败次数过多，请 15 分钟后再试"
	}
	return false, ""
}

// RecordLoginFailureContext 沿请求 ctx 累加登录失败计数。
func RecordLoginFailureContext(ctx context.Context, redisManager *platformredis.Manager, username string, ip string) {
	client, err := redisManager.Client()
	if err != nil {
		return
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	userKey := platformredis.Key("login:fail:user", username)
	ipKey := platformredis.Key("login:fail:ip", ip)
	pipe := client.Pipeline()
	pipe.Incr(ctx, userKey)
	pipe.Expire(ctx, userKey, 15*time.Minute)
	pipe.Incr(ctx, ipKey)
	pipe.Expire(ctx, ipKey, 15*time.Minute)
	_, _ = pipe.Exec(ctx)
}

// ClearLoginFailureContext 沿请求 ctx 清除登录失败计数。
func ClearLoginFailureContext(ctx context.Context, redisManager *platformredis.Manager, username string, ip string) {
	client, err := redisManager.Client()
	if err != nil {
		return
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	_ = client.Del(ctx, platformredis.Key("login:fail:user", username), platformredis.Key("login:fail:ip", ip)).Err()
}

// boundedIfZero 为没有 deadline 的调用补上短超时；已有 ctx 仅继承取消信号。
func boundedIfZero(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		return kernel.BoundedContext(timeout)
	}
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, timeout)
}

func SmsCodeHash(scene verifications.VerificationScene, phone string, code string) string {
	code = NormalizeSmsCode(code)
	mac := hmac.New(sha256.New, []byte(config.Cfg.JWTSecret+":sms-code-v1"))
	_, _ = mac.Write([]byte(fmt.Sprintf("%s:%s:%s", scene, phone, code)))
	return hex.EncodeToString(mac.Sum(nil))
}

func RandomNumericCode(length int) (string, error) {
	var code strings.Builder
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		code.WriteByte(byte('0' + n.Int64()))
	}
	return code.String(), nil
}

func InStringList(items []string, value string) bool {
	for _, item := range items {
		if strings.TrimSpace(item) == value {
			return true
		}
	}
	return false
}
