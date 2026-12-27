package application

import (
	"context"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"gorm.io/gorm"

	authmodel "mfncanvas/internal/modules/auth/model"
	authrepository "mfncanvas/internal/modules/auth/repository"
	authsvc "mfncanvas/internal/modules/auth/service"
	userssvc "mfncanvas/internal/modules/users/service"
	audit "mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/config"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
)

func (svc Service) newSession(ctx context.Context, store *gorm.DB, redisManager *platformredis.Manager, account userssvc.AuthAccount, meta authsvc.SessionMeta) (AuthSession, error) {
	nowTime := time.Now().UTC()
	now := nowTime.Format(time.RFC3339)
	refreshToken, refreshHash := authsvc.NewRefreshToken()
	session := authmodel.UserSession{
		ID:               kernel.PrefixedID("session"),
		UserID:           account.ID,
		JTI:              uuid.NewString(),
		RefreshTokenHash: refreshHash,
		DeviceID:         strings.TrimSpace(meta.DeviceID),
		DeviceName:       kernel.FirstNonBlankRaw(meta.DeviceName, authsvc.DescribeDevice(meta.UserAgent)),
		IP:               meta.IP,
		UserAgent:        authsvc.Truncate(meta.UserAgent, 512),
		CreatedAt:        now,
		LastSeenAt:       now,
		ExpiresAt:        nowTime.Add(authsvc.RefreshTokenTTL()).Format(time.RFC3339),
	}
	if err := authrepository.NewStore(store).WithContext(ctx).SaveSession(session); err != nil {
		return AuthSession{}, err
	}
	authsvc.CacheSessionContext(ctx, redisManager, session)
	return svc.buildAuthSession(store, account, session, refreshToken)
}

// RefreshSession 轮换 Refresh Token 并签发新的 Access Token。
func (svc Service) RefreshSession(ctx context.Context, redisManager *platformredis.Manager, refreshToken string, meta authsvc.SessionMeta) (AuthSession, error) {
	store := svc.store.WithContext(ctx)
	repo := authrepository.NewStore(store).WithContext(ctx)
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" {
		return AuthSession{}, authsvc.NewCredentialError("登录状态已失效，请重新登录")
	}
	hash := authsvc.HashToken(refreshToken)
	session, ok, err := repo.GetSessionByRefreshHash(hash)
	if err != nil {
		return AuthSession{}, err
	}
	if !ok {
		// 上一代 token：宽限窗内是多 Tab 并发刷新（可重试，不吊销）；窗外重放才是盗用。
		prev, found, prevErr := repo.GetSessionByPreviousRefreshHash(hash)
		if prevErr != nil {
			return AuthSession{}, prevErr
		}
		if found && prev.RevokedAt == "" && authsvc.WithinRefreshGrace(prev.RotatedAt, time.Now().UTC()) {
			return AuthSession{}, authsvc.NewRefreshInProgressError()
		}
		reuseSessionID := authsvc.PopReuseSessionContext(ctx, redisManager, hash)
		if reuseSessionID == "" && found {
			reuseSessionID = prev.ID
		}
		if reuseSessionID != "" {
			if revokeErr := authsvc.RevokeSessionByIDContext(ctx, store, redisManager, reuseSessionID); revokeErr != nil {
				// 撤销重放会话失败属于基础设施错误，不能误判为凭证无效而清除前端 Cookie。
				return AuthSession{}, revokeErr
			}
			authsvc.RecordRiskEventContext(ctx, store, "refresh_token_reuse", "", meta.IP, meta.DeviceID, "", "检测到刷新令牌重复使用，已吊销会话")
		}
		return AuthSession{}, authsvc.NewCredentialError("登录状态已失效，请重新登录")
	}
	if session.RevokedAt != "" || authsvc.SessionExpired(session) {
		return AuthSession{}, authsvc.NewCredentialError("登录状态已失效，请重新登录")
	}
	account, found, err := userssvc.FindAuthAccountByID(store, session.UserID)
	if err != nil {
		return AuthSession{}, err
	}
	if !found || account.Status == userssvc.AuthStatusBan {
		if err := authsvc.RevokeSessionByIDContext(ctx, store, redisManager, session.ID); err != nil {
			return AuthSession{}, err
		}
		return AuthSession{}, authsvc.NewCredentialError("账号已被禁用")
	}
	oldHash := session.RefreshTokenHash
	newRefreshToken, newRefreshHash := authsvc.NewRefreshToken()
	nowTime := time.Now().UTC()
	now := nowTime.Format(time.RFC3339)
	session.RefreshTokenHash = newRefreshHash
	session.ExpiresAt = nowTime.Add(authsvc.RefreshTokenTTL()).Format(time.RFC3339)
	session.LastSeenAt = now
	session.DeviceID = kernel.FirstNonBlankRaw(meta.DeviceID, session.DeviceID)
	session.IP = meta.IP
	session.UserAgent = authsvc.Truncate(kernel.FirstNonBlankRaw(meta.UserAgent, session.UserAgent), 512)
	// CAS 轮换：并发 refresh 时 RowsAffected=0；旧哈希与轮换时间、设备/IP/UA 同事务落库。
	rotated, err := repo.RotateSessionRefresh(session, oldHash, session.LastSeenAt)
	if err != nil {
		return AuthSession{}, err
	}
	if !rotated {
		// CAS 未命中需精确区分：若会话已吊销/过期/不存在或已超出宽限窗，必须返回 401 凭证失效；
		// 仅确认已被并发刷新赢家轮换且仍在宽限窗内时，才返回可重试的 409 refresh_in_progress。
		latest, exists, latestErr := repo.GetSessionByID(session.ID)
		if latestErr != nil {
			return AuthSession{}, latestErr
		}
		if !exists || latest.RevokedAt != "" || authsvc.SessionExpired(latest) {
			return AuthSession{}, authsvc.NewCredentialError("登录状态已失效，请重新登录")
		}
		if latest.PreviousRefreshHash == oldHash && authsvc.WithinRefreshGrace(latest.RotatedAt, time.Now().UTC()) {
			return AuthSession{}, authsvc.NewRefreshInProgressError()
		}
		return AuthSession{}, authsvc.NewCredentialError("登录状态已失效，请重新登录")
	}
	authsvc.MarkRefreshReuseContext(ctx, redisManager, oldHash, session.ID)
	authsvc.CacheSessionContext(ctx, redisManager, session)
	return svc.buildAuthSession(store, account, session, newRefreshToken)
}

// SessionIDByRefreshToken 按 refresh Cookie 解析仍有效的会话 ID，用于登出时同时撤销 refresh 会话。
// 返回 (sessionID, found, error)：found=false 表示凭证不存在/已失效，error 仅用于基础设施失败。
func (svc Service) SessionIDByRefreshToken(refreshToken string) (string, bool, error) {
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" {
		return "", false, nil
	}
	session, ok, err := authrepository.NewStore(svc.store).GetSessionByRefreshHash(authsvc.HashToken(refreshToken))
	if err != nil {
		return "", false, err
	}
	if !ok || session.RevokedAt != "" || authsvc.SessionExpired(session) {
		return "", false, nil
	}
	return session.ID, true, nil
}

// RevokeUserSessions 吊销用户全部会话，可保留当前会话。
func (svc Service) RevokeUserSessions(ctx context.Context, redisManager *platformredis.Manager, userID string, exceptSessionID string) error {
	store := svc.store.WithContext(ctx)
	if err := authrepository.NewStore(store).WithContext(ctx).RevokeUserSessions(userID, exceptSessionID, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	return authsvc.ClearSessionCacheContext(ctx, store, redisManager, userID, exceptSessionID)
}

// AdminRevokeUserSessions 管理端吊销指定用户会话并写审计，审计与 DB 吊销同事务。
func (svc Service) AdminRevokeUserSessions(ctx context.Context, redisManager *platformredis.Manager, actorID, userID string) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return kernel.BadRequest("用户不存在")
	}
	err := svc.store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := authrepository.NewStore(tx).WithContext(ctx).RevokeUserSessions(userID, "", time.Now().UTC().Format(time.RFC3339)); err != nil {
			return err
		}
		if strings.TrimSpace(actorID) != "" {
			return audit.AppendAdminAudit(tx, actorID, "user.sessions.revoke", "user", userID, "吊销用户全部会话", nil)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return authsvc.ClearSessionCacheContext(ctx, svc.store, redisManager, userID, "")
}

// SessionIDFromToken 解析 Token 中的会话 ID。
func SessionIDFromToken(tokenText string) (string, bool) {
	claims, err := authsvc.ParseToken(tokenText)
	if err != nil {
		return "", false
	}
	return claims.SessionID, true
}

func (svc Service) buildAuthSession(store *gorm.DB, account userssvc.AuthAccount, session authmodel.UserSession, refreshToken string) (AuthSession, error) {
	token, expiresIn, err := newAccessToken(account, session)
	if err != nil {
		return AuthSession{}, err
	}
	user, err := svc.buildAuthUser(store, account)
	if err != nil {
		return AuthSession{}, err
	}
	return AuthSession{
		Token:        token,
		RefreshToken: refreshToken,
		ExpiresIn:    int64(expiresIn.Seconds()),
		User:         user,
	}, nil
}

func newAccessToken(account userssvc.AuthAccount, session authmodel.UserSession) (string, time.Duration, error) {
	ttl := authsvc.AccessTokenTTL()
	claims := authsvc.TokenClaims{
		UserID:    account.ID,
		Username:  account.Username,
		Role:      account.Role,
		SessionID: session.ID,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        session.JTI,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(ttl)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Subject:   account.ID,
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(config.Cfg.JWTSecret))
	return token, ttl, err
}
