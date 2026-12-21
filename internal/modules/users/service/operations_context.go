package service

import (
	"context"
	settingssvc "mfncanvas/internal/modules/settings/service"

	usersdto "mfncanvas/internal/modules/users/dto"
)

func WithUser(ctx context.Context, user usersdto.AuthUser) context.Context {
	return context.WithValue(ctx, settingssvc.UserContextKey{}, user)
}

func UserFromContext(ctx context.Context) (usersdto.AuthUser, bool) {
	user, ok := ctx.Value(settingssvc.UserContextKey{}).(usersdto.AuthUser)
	return user, ok
}
