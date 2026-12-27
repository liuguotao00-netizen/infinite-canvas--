package service

import (
	"context"
	"errors"
	"net/http"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/auth/sessionhttp"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	platformredis "mfncanvas/internal/platform/redis"
)

// RevalidateRealtimeSession 在实时连接心跳/定时复查时重验登录凭证、会话未撤销与账号未禁用。
func RevalidateRealtimeSession(ctx context.Context, store *gorm.DB, redisManager *platformredis.Manager, r *http.Request, ownerKey string) error {
	token, _, tokenErr := sessionhttp.ParseRequestToken(r)
	if tokenErr != nil || token == "" {
		return errors.New("登录状态已失效")
	}
	userID, ok := ActiveUserIDContext(ctx, store, redisManager, token)
	if !ok || userID == "" || userID != ownerKey {
		return errors.New("登录状态已失效")
	}
	user, found, err := userssvc.GetUserByID(store.WithContext(ctx), userID)
	if err != nil {
		return err
	}
	if !found || user.Status == usersdto.UserStatusBan {
		return errors.New("账号已被禁用")
	}
	return nil
}
