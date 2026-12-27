package service

import (
	"context"
	"time"

	gorm "gorm.io/gorm"

	authdto "mfncanvas/internal/modules/auth/dto"
	authrepository "mfncanvas/internal/modules/auth/repository"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
)

// LogoutSession 吊销单个会话。
func LogoutSession(store *gorm.DB, ctx context.Context, redisManager *platformredis.Manager, sessionID string) error {
	return RevokeSessionByIDContext(ctx, store, redisManager, sessionID)
}

// RevokeSession 吊销指定用户的一个会话。
func RevokeSession(store *gorm.DB, ctx context.Context, redisManager *platformredis.Manager, userID string, sessionID string) error {
	session, ok, err := authrepository.NewStore(store).WithContext(ctx).GetSessionByID(sessionID)
	if err != nil {
		return err
	}
	if !ok || session.UserID != userID {
		return kernel.NotFound("会话不存在")
	}
	return RevokeSessionByIDContext(ctx, store, redisManager, sessionID)
}

// ListSessions 返回用户当前有效的登录设备。
func ListSessions(store *gorm.DB, ctx context.Context, userID string, currentSessionID string) ([]authdto.SessionView, error) {
	sessions, err := authrepository.NewStore(store).WithContext(ctx).ListActiveSessions(userID, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	views := make([]authdto.SessionView, 0, len(sessions))
	for _, session := range sessions {
		views = append(views, authdto.SessionView{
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
