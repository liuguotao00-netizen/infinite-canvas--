package service

import (
	"context"

	kernel "mfncanvas/internal/platform/kernel"

	authrepository "mfncanvas/internal/modules/auth/repository"

	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/big"

	goredis "github.com/redis/go-redis/v9"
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

// LoginLockOptions 控制登录失败锁定检查在 Redis 故障时的降级策略。
// FailClosed 为 nil 时按运行环境决定：生产环境默认 fail-closed（防 Redis 故障导致暴力破解失控），
// 非生产环境默认 fail-open 以兼容未启动 Redis 的单测/本地调试。
type LoginLockOptions struct {
	FailClosed *bool
}

// LoginLockedContext 沿请求 ctx 查询登录失败锁定状态（采用环境默认故障策略）。
func LoginLockedContext(ctx context.Context, redisManager *platformredis.Manager, username string, ip string) (bool, string) {
	return LoginLockedWithOptions(ctx, redisManager, username, ip, LoginLockOptions{})
}

// LoginIPLockedWithOptions 沿请求 ctx 执行第一层（IP 与 IP×提交标识）防爆破锁定检查。
// 该层仅依赖客户端 IP 与请求提交的原始标识，绝不关联数据库账号，避免暴露手机号绑定关系。
// 返回值 unavailable=true 表示 Redis 不可用且 fail-closed。
func LoginIPLockedWithOptions(ctx context.Context, redisManager *platformredis.Manager, submittedIdentifier string, ip string, opts LoginLockOptions) (locked bool, unavailable bool, msg string) {
	failClosed := config.IsProduction()
	if opts.FailClosed != nil {
		failClosed = *opts.FailClosed
	}
	if redisManager == nil {
		if failClosed {
			slog.Warn("login lock check fail-closed: redis manager not configured")
			return true, true, "登录安全校验服务暂不可用，请稍后再试"
		}
		return false, false, ""
	}
	client, err := redisManager.Client()
	if err != nil {
		if failClosed {
			slog.Warn("login lock check fail-closed: redis client unavailable", "err", err)
			return true, true, "登录安全校验服务暂不可用，请稍后再试"
		}
		return false, false, ""
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	ipKey := platformredis.Key("login:fail:ip", ip)
	ipFails, ipErr := client.Get(ctx, ipKey).Int()
	if ipErr != nil && !errors.Is(ipErr, goredis.Nil) {
		if failClosed {
			slog.Warn("login lock check fail-closed: read ip fail counter failed", "err", ipErr)
			return true, true, "登录安全校验服务暂不可用，请稍后再试"
		}
		ipFails = 0
	}
	if ipFails >= 20 {
		return true, false, "登录失败次数过多，请 15 分钟后再试"
	}
	if submittedIdentifier != "" {
		ipIDKey := platformredis.Key("login:fail:ip_id", ip, submittedIdentifier)
		ipIDFails, ipIDErr := client.Get(ctx, ipIDKey).Int()
		if ipIDErr != nil && !errors.Is(ipIDErr, goredis.Nil) {
			if failClosed {
				slog.Warn("login lock check fail-closed: read ip-identifier fail counter failed", "err", ipIDErr)
				return true, true, "登录安全校验服务暂不可用，请稍后再试"
			}
			ipIDFails = 0
		}
		if ipIDFails >= 5 {
			return true, false, "登录失败次数过多，请 15 分钟后再试"
		}
	}
	return false, false, ""
}

// LoginAccountLockedWithOptions 沿请求 ctx 执行第二层（账号级）锁定检查。
// 命中时调用方必须仍执行等耗时 bcrypt 并返回与密码错误一致的文案，彻底杜绝账号/手机号绑定侧信道。
func LoginAccountLockedWithOptions(ctx context.Context, redisManager *platformredis.Manager, identifiers []string, opts LoginLockOptions) (locked bool, unavailable bool) {
	failClosed := config.IsProduction()
	if opts.FailClosed != nil {
		failClosed = *opts.FailClosed
	}
	if redisManager == nil {
		if failClosed {
			slog.Warn("login account lock check fail-closed: redis manager not configured")
			return true, true
		}
		return false, false
	}
	client, err := redisManager.Client()
	if err != nil {
		if failClosed {
			slog.Warn("login account lock check fail-closed: redis client unavailable", "err", err)
			return true, true
		}
		return false, false
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	seen := make(map[string]struct{}, len(identifiers))
	for _, identifier := range identifiers {
		if identifier == "" {
			continue
		}
		if _, dup := seen[identifier]; dup {
			continue
		}
		seen[identifier] = struct{}{}
		userKey := platformredis.Key("login:fail:user", identifier)
		userFails, userErr := client.Get(ctx, userKey).Int()
		if userErr != nil && !errors.Is(userErr, goredis.Nil) {
			if failClosed {
				slog.Warn("login account lock check fail-closed: read user fail counter failed", "err", userErr)
				return true, true
			}
			continue
		}
		if userFails >= 5 {
			return true, false
		}
	}
	return false, false
}

// LoginLockedWithOptions 沿请求 ctx 综合查询登录失败锁定状态（兼容既有检测与测试入口）。
func LoginLockedWithOptions(ctx context.Context, redisManager *platformredis.Manager, username string, ip string, opts LoginLockOptions) (bool, string) {
	if locked, _, msg := LoginIPLockedWithOptions(ctx, redisManager, username, ip, opts); locked {
		return true, msg
	}
	if locked, unavailable := LoginAccountLockedWithOptions(ctx, redisManager, []string{username}, opts); locked {
		if unavailable {
			return true, "登录安全校验服务暂不可用，请稍后再试"
		}
		return true, "账号登录失败次数过多，请 15 分钟后再试"
	}
	return false, ""
}

// RecordLoginFailureContext 沿请求 ctx 累加登录失败计数。
func RecordLoginFailureContext(ctx context.Context, redisManager *platformredis.Manager, username string, ip string) {
	RecordLoginFailureKeysContext(ctx, redisManager, ip, username)
}

// RecordLoginFailureKeysContext 对同一登录失败请求累加两层失败计数：
// - 第一层：IP 计数 + (IP × 首个提交标识) 计数（不关联数据库账号，防止跨标识侧信道）；
// - 第二层：去重累加全部账号标识维度（如手机号与对应用户名），防止混用绕过单账号 5 次锁定。
func RecordLoginFailureKeysContext(ctx context.Context, redisManager *platformredis.Manager, ip string, identifiers ...string) {
	if redisManager == nil {
		return
	}
	client, err := redisManager.Client()
	if err != nil {
		return
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	pipe := client.Pipeline()
	if len(identifiers) > 0 && identifiers[0] != "" {
		ipIDKey := platformredis.Key("login:fail:ip_id", ip, identifiers[0])
		pipe.Incr(ctx, ipIDKey)
		pipe.Expire(ctx, ipIDKey, 15*time.Minute)
	}
	seen := make(map[string]struct{}, len(identifiers))
	for _, identifier := range identifiers {
		if identifier == "" {
			continue
		}
		if _, dup := seen[identifier]; dup {
			continue
		}
		seen[identifier] = struct{}{}
		userKey := platformredis.Key("login:fail:user", identifier)
		pipe.Incr(ctx, userKey)
		pipe.Expire(ctx, userKey, 15*time.Minute)
	}
	ipKey := platformredis.Key("login:fail:ip", ip)
	pipe.Incr(ctx, ipKey)
	pipe.Expire(ctx, ipKey, 15*time.Minute)
	_, _ = pipe.Exec(ctx)
}

// ClearLoginFailureContext 沿请求 ctx 只清除用户维度失败计数；
// IP 维度计数必须按 TTL 自然衰减，否则攻击者可交替登录自有账号反复归零 IP 防护（密码喷洒）。
func ClearLoginFailureContext(ctx context.Context, redisManager *platformredis.Manager, username string) {
	if redisManager == nil || username == "" {
		return
	}
	client, err := redisManager.Client()
	if err != nil {
		return
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	_ = client.Del(ctx, platformredis.Key("login:fail:user", username)).Err()
}

// ClearLoginIPIdentifierFailureContext 清除当前 IP 对指定提交标识的失败计数（登录成功后调用）。
func ClearLoginIPIdentifierFailureContext(ctx context.Context, redisManager *platformredis.Manager, ip string, submittedIdentifier string) {
	if redisManager == nil || ip == "" || submittedIdentifier == "" {
		return
	}
	client, err := redisManager.Client()
	if err != nil {
		return
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	_ = client.Del(ctx, platformredis.Key("login:fail:ip_id", ip, submittedIdentifier)).Err()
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
