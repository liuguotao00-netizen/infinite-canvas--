package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"mfncanvas/internal/config"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const refreshReuseKeyPrefix = "refresh:reuse:"

// SessionMeta 登录请求的客户端信息。
type SessionMeta struct {
	IP         string
	UserAgent  string
	DeviceID   string
	DeviceName string
}

func newSession(user model.User, meta SessionMeta) (model.AuthSession, error) {
	nowTime := time.Now()
	refreshToken, refreshHash := newRefreshToken()
	session := model.UserSession{
		ID:               newID("session"),
		UserID:           user.ID,
		JTI:              uuid.NewString(),
		RefreshTokenHash: refreshHash,
		DeviceID:         strings.TrimSpace(meta.DeviceID),
		DeviceName:       firstNonEmpty(meta.DeviceName, describeDevice(meta.UserAgent)),
		IP:               meta.IP,
		UserAgent:        truncate(meta.UserAgent, 512),
		CreatedAt:        now(),
		LastSeenAt:       now(),
		ExpiresAt:        nowTime.Add(refreshTokenTTL()).UTC().Format(time.RFC3339),
	}
	if err := repository.SaveSession(session); err != nil {
		return model.AuthSession{}, err
	}
	cacheSession(session)
	return buildAuthSession(user, session, refreshToken)
}

// RefreshSession 轮换 Refresh Token 并签发新的 Access Token。
func RefreshSession(refreshToken string, meta SessionMeta) (model.AuthSession, error) {
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" {
		return model.AuthSession{}, safeMessageError{message: "登录状态已失效，请重新登录"}
	}
	hash := hashToken(refreshToken)
	session, ok, err := repository.GetSessionByRefreshHash(hash)
	if err != nil {
		return model.AuthSession{}, err
	}
	if !ok {
		reuseSessionID := popReuseSession(hash)
		if reuseSessionID != "" {
			_ = revokeSessionByID(reuseSessionID)
			recordRiskEvent("refresh_token_reuse", "", meta.IP, meta.DeviceID, "", "检测到刷新令牌重复使用，已吊销会话")
		}
		return model.AuthSession{}, safeMessageError{message: "登录状态已失效，请重新登录"}
	}
	if session.RevokedAt != "" || sessionExpired(session) {
		return model.AuthSession{}, safeMessageError{message: "登录状态已失效，请重新登录"}
	}
	user, found, err := repository.GetUserByID(session.UserID)
	if err != nil {
		return model.AuthSession{}, err
	}
	if !found || user.Status == model.UserStatusBan {
		_ = revokeSessionByID(session.ID)
		return model.AuthSession{}, safeMessageError{message: "账号已被禁用"}
	}
	oldHash := session.RefreshTokenHash
	newRefreshToken, newRefreshHash := newRefreshToken()
	session.RefreshTokenHash = newRefreshHash
	session.ExpiresAt = time.Now().Add(refreshTokenTTL()).UTC().Format(time.RFC3339)
	session.LastSeenAt = now()
	session.DeviceID = firstNonEmpty(meta.DeviceID, session.DeviceID)
	session.IP = meta.IP
	session.UserAgent = truncate(firstNonEmpty(meta.UserAgent, session.UserAgent), 512)
	if err := repository.UpdateSessionRefresh(session.ID, newRefreshHash, session.ExpiresAt, session.LastSeenAt); err != nil {
		return model.AuthSession{}, err
	}
	markRefreshReuse(oldHash, session.ID)
	cacheSession(session)
	return buildAuthSession(user, session, newRefreshToken)
}

// LogoutSession 吊销单个会话。
func LogoutSession(sessionID string) error {
	return revokeSessionByID(sessionID)
}

// RevokeSession 吊销指定用户的一个会话。
func RevokeSession(userID string, sessionID string) error {
	session, ok, err := repository.GetSessionByID(sessionID)
	if err != nil {
		return err
	}
	if !ok || session.UserID != userID {
		return safeMessageError{message: "会话不存在"}
	}
	return revokeSessionByID(sessionID)
}

// RevokeUserSessions 吊销用户全部会话，可保留当前会话。
func RevokeUserSessions(userID string, exceptSessionID string) error {
	if err := repository.RevokeUserSessions(userID, exceptSessionID, now()); err != nil {
		return err
	}
	clearSessionCache(userID, exceptSessionID)
	return nil
}

// ListSessions 返回用户当前有效的登录设备。
func ListSessions(userID string, currentSessionID string) ([]model.SessionView, error) {
	sessions, err := repository.ListActiveSessions(userID, now())
	if err != nil {
		return nil, err
	}
	views := make([]model.SessionView, 0, len(sessions))
	for _, session := range sessions {
		views = append(views, model.SessionView{
			ID:         session.ID,
			DeviceID:   session.DeviceID,
			DeviceName: session.DeviceName,
			IP:         session.IP,
			CreatedAt:  session.CreatedAt,
			LastSeenAt: session.LastSeenAt,
			ExpiresAt:  session.ExpiresAt,
			Current:    session.ID == currentSessionID,
		})
	}
	return views, nil
}

// SessionIDFromToken 解析 Token 中的会话 ID。
func SessionIDFromToken(tokenText string) (string, bool) {
	claims, err := ParseToken(tokenText)
	if err != nil {
		return "", false
	}
	return claims.SessionID, true
}

// AccessTokenUser 校验 Access Token 与会话状态后返回用户。
func AccessTokenUser(tokenText string) (model.AuthUser, TokenClaims, bool) {
	claims, err := ParseToken(tokenText)
	if err != nil {
		return model.AuthUser{}, TokenClaims{}, false
	}
	if claims.SessionID == "" || !sessionActive(claims.SessionID) {
		return model.AuthUser{}, TokenClaims{}, false
	}
	user, ok, err := repository.GetUserByID(claims.UserID)
	if err != nil || !ok {
		return model.AuthUser{}, TokenClaims{}, false
	}
	if user.Status == model.UserStatusBan {
		return model.AuthUser{}, TokenClaims{}, false
	}
	return ToAuthUser(user), claims, true
}

func buildAuthSession(user model.User, session model.UserSession, refreshToken string) (model.AuthSession, error) {
	token, expiresIn, err := newAccessToken(user, session)
	if err != nil {
		return model.AuthSession{}, err
	}
	return model.AuthSession{
		Token:        token,
		RefreshToken: refreshToken,
		ExpiresIn:    int64(expiresIn.Seconds()),
		User:         ToAuthUser(user),
	}, nil
}

func newAccessToken(user model.User, session model.UserSession) (string, time.Duration, error) {
	ttl := accessTokenTTL()
	claims := TokenClaims{
		UserID:    user.ID,
		Username:  user.Username,
		Role:      user.Role,
		SessionID: session.ID,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        session.JTI,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(ttl)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Subject:   user.ID,
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(config.Cfg.JWTSecret))
	return token, ttl, err
}

func newRefreshToken() (string, string) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	return token, hashToken(token)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func accessTokenTTL() time.Duration {
	return time.Duration(config.Cfg.AccessTokenMinutes) * time.Minute
}

func refreshTokenTTL() time.Duration {
	return time.Duration(config.Cfg.RefreshTokenDays) * 24 * time.Hour
}

func sessionExpired(session model.UserSession) bool {
	expiresAt, err := time.Parse(time.RFC3339, session.ExpiresAt)
	if err != nil {
		return true
	}
	return time.Now().After(expiresAt)
}

func cacheSession(session model.UserSession) {
	client, err := repository.Redis()
	if err != nil {
		return
	}
	ttl := time.Until(time.Now().Add(refreshTokenTTL()))
	_ = client.Set(context.Background(), repository.RedisKey("session", session.ID), "active", ttl).Err()
}

func sessionActive(sessionID string) bool {
	client, err := repository.Redis()
	if err != nil {
		return false
	}
	ctx := context.Background()
	key := repository.RedisKey("session", sessionID)
	value, err := client.Get(ctx, key).Result()
	if err == nil {
		return value == "active"
	}
	if err != redis.Nil {
		return false
	}
	session, ok, err := repository.GetSessionByID(sessionID)
	if err != nil || !ok || session.RevokedAt != "" || sessionExpired(session) {
		return false
	}
	cacheSession(session)
	return true
}

func revokeSessionByID(sessionID string) error {
	if sessionID == "" {
		return nil
	}
	if err := repository.RevokeSession(sessionID, now()); err != nil {
		return err
	}
	client, err := repository.Redis()
	if err != nil {
		return err
	}
	_ = client.Del(context.Background(), repository.RedisKey("session", sessionID)).Err()
	return nil
}

func clearSessionCache(userID string, exceptSessionID string) {
	client, err := repository.Redis()
	if err != nil {
		return
	}
	sessions, err := repository.ListActiveSessions(userID, now())
	if err != nil {
		return
	}
	ctx := context.Background()
	for _, session := range sessions {
		if session.ID == exceptSessionID {
			continue
		}
		_ = client.Del(ctx, repository.RedisKey("session", session.ID)).Err()
	}
}

func markRefreshReuse(hash string, sessionID string) {
	client, err := repository.Redis()
	if err != nil {
		return
	}
	_ = client.Set(context.Background(), repository.RedisKey(refreshReuseKeyPrefix+hash), sessionID, refreshTokenTTL()).Err()
}

func popReuseSession(hash string) string {
	client, err := repository.Redis()
	if err != nil {
		return ""
	}
	key := repository.RedisKey(refreshReuseKeyPrefix + hash)
	sessionID, err := client.Get(context.Background(), key).Result()
	if err != nil {
		return ""
	}
	_ = client.Del(context.Background(), key).Err()
	return sessionID
}

func describeDevice(userAgent string) string {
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

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return value[:max]
}
