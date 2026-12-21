package service

import (
	kernel "mfncanvas/internal/platform/kernel"

	authrepository "mfncanvas/internal/modules/auth/repository"

	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"

	gorm "gorm.io/gorm"

	authdto "mfncanvas/internal/modules/auth/dto"
	"mfncanvas/internal/platform/config"

	platformredis "mfncanvas/internal/platform/redis"
	"strings"
	"time"
)

const refreshReuseKeyPrefix = "refresh:reuse:"

// SessionMeta 登录请求的客户端信息。
type SessionMeta struct {
	IP         string
	UserAgent  string
	DeviceID   string
	DeviceName string
}

func NewRefreshToken() (string, string) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	return token, HashToken(token)
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func AccessTokenTTL() time.Duration {
	return time.Duration(config.Cfg.AccessTokenMinutes) * time.Minute
}

func RefreshTokenTTL() time.Duration {
	return time.Duration(config.Cfg.RefreshTokenDays) * 24 * time.Hour
}

func SessionExpired(session authdto.UserSession) bool {
	expiresAt, err := time.Parse(time.RFC3339, session.ExpiresAt)
	if err != nil {
		return true
	}
	return time.Now().After(expiresAt)
}

// CacheSessionContext 允许请求/worker 链路传入 ctx 刷新会话缓存。
func CacheSessionContext(ctx context.Context, redisManager *platformredis.Manager, session authdto.UserSession) {
	client, err := redisManager.Client()
	if err != nil {
		return
	}
	ttl := RefreshTokenTTL()
	_ = client.Set(ctx, platformredis.Key("session", session.ID), "active", ttl).Err()
}

// SessionActiveContext 沿请求 ctx 校验数据库会话状态；Redis 仅作正向缓存加速，
// 绝不把缓存 "active" 当作已吊销会话仍有效的依据。
func SessionActiveContext(ctx context.Context, store *gorm.DB, redisManager *platformredis.Manager, sessionID string) bool {
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	session, ok, err := authrepository.NewStore(store.WithContext(ctx)).GetSessionByID(sessionID)
	if err != nil || !ok || session.RevokedAt != "" || SessionExpired(session) {
		return false
	}
	CacheSessionContext(ctx, redisManager, session)
	return true
}

// RevokeSessionByIDContext 沿请求 ctx 吊销会话并删除 Redis 缓存。
func RevokeSessionByIDContext(ctx context.Context, store *gorm.DB, redisManager *platformredis.Manager, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	if err := authrepository.NewStore(store.WithContext(ctx)).RevokeSession(sessionID, kernel.Now()); err != nil {
		return err
	}
	if redisManager == nil {
		return nil
	}
	client, err := redisManager.Client()
	if err != nil {
		return err
	}
	if err := client.Del(ctx, platformredis.Key("session", sessionID)).Err(); err != nil {
		return err
	}
	return nil
}

// ClearSessionCacheContext 沿请求 ctx 清理用户其余会话缓存。
// 必须列出含已吊销在内的全部会话，否则吊销后 ListActiveSessions 为空会导致缓存残留。
// Redis 故障必须显式返回，禁止把缓存未失效当成已失效。
func ClearSessionCacheContext(ctx context.Context, store *gorm.DB, redisManager *platformredis.Manager, userID string, exceptSessionID string) error {
	if redisManager == nil {
		return nil
	}
	client, err := redisManager.Client()
	if err != nil {
		return err
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	sessions, err := authrepository.NewStore(store.WithContext(ctx)).ListUserSessions(userID)
	if err != nil {
		return err
	}
	for _, session := range sessions {
		if session.ID == exceptSessionID {
			continue
		}
		if err := client.Del(ctx, platformredis.Key("session", session.ID)).Err(); err != nil {
			return err
		}
	}
	return nil
}

// MarkRefreshReuseContext 沿请求 ctx 记录旧 refresh token 重放标记。
func MarkRefreshReuseContext(ctx context.Context, redisManager *platformredis.Manager, hash string, sessionID string) {
	client, err := redisManager.Client()
	if err != nil {
		return
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	_ = client.Set(ctx, platformredis.Key(refreshReuseKeyPrefix+hash), sessionID, RefreshTokenTTL()).Err()
}

// PopReuseSessionContext 沿请求 ctx 取出并删除重放标记。
func PopReuseSessionContext(ctx context.Context, redisManager *platformredis.Manager, hash string) string {
	client, err := redisManager.Client()
	if err != nil {
		return ""
	}
	ctx, cancel := boundedIfZero(ctx, 3*time.Second)
	defer cancel()
	key := platformredis.Key(refreshReuseKeyPrefix + hash)
	sessionID, err := client.Get(ctx, key).Result()
	if err != nil {
		return ""
	}
	_ = client.Del(ctx, key).Err()
	return sessionID
}

func DescribeDevice(userAgent string) string {
	lower := strings.ToLower(userAgent)
	browser := "未知浏览器"
	switch {
	case strings.Contains(lower, "edg/"):
		browser = "Edge"
	case strings.Contains(lower, "chrome/"):
		browser = "Chrome"
	case strings.Contains(lower, "safari/") && !strings.Contains(lower, "chrome/"):
		browser = "Safari"
	case strings.Contains(lower, "firefox/"):
		browser = "Firefox"
	}
	system := "未知系统"
	switch {
	case strings.Contains(lower, "windows"):
		system = "Windows"
	case strings.Contains(lower, "mac os"):
		system = "macOS"
	case strings.Contains(lower, "android"):
		system = "Android"
	case strings.Contains(lower, "iphone") || strings.Contains(lower, "ipad"):
		system = "iOS"
	case strings.Contains(lower, "linux"):
		system = "Linux"
	}
	return browser + " / " + system
}

func Truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return value[:max]
}
