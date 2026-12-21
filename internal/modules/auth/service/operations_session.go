package service

import (
	"context"

	gorm "gorm.io/gorm"

	"mfncanvas/internal/platform/kernel"

	settingssvc "mfncanvas/internal/modules/settings/service"

	authrepository "mfncanvas/internal/modules/auth/repository"

	authdto "mfncanvas/internal/modules/auth/dto"

	platformredis "mfncanvas/internal/platform/redis"
)

// LogoutSession 吊销单个会话。
func LogoutSession(store *gorm.DB, ctx context.Context, redisManager *platformredis.Manager, sessionID string) error {
	return RevokeSessionByIDContext(ctx, store, redisManager, sessionID)
}

// RevokeSession 吊销指定用户的一个会话。
func RevokeSession(store *gorm.DB, ctx context.Context, redisManager *platformredis.Manager, userID string, sessionID string) error {
	session, ok, err := authrepository.NewStore(store.WithContext(ctx)).GetSessionByID(sessionID)
	if err != nil {
		return err
	}
	if !ok || session.UserID != userID {
		return settingssvc.SafeMessageError{Message: "会话不存在"}
	}
	return RevokeSessionByIDContext(ctx, store, redisManager, sessionID)
}

// ListSessions 返回用户当前有效的登录设备。
func ListSessions(store *gorm.DB, ctx context.Context, userID string, currentSessionID string) ([]authdto.SessionView, error) {
	sessions, err := authrepository.NewStore(store.WithContext(ctx)).ListActiveSessions(userID, kernel.Now())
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
