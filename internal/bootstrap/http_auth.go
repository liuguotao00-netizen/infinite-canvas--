package bootstrap

import (
	"context"

	gorm "gorm.io/gorm"

	authapp "mfncanvas/internal/modules/auth/application"
	authdto "mfncanvas/internal/modules/auth/dto"
	authhandler "mfncanvas/internal/modules/auth/handler"
	authsvc "mfncanvas/internal/modules/auth/service"
	userssvc "mfncanvas/internal/modules/users/service"
	redis "mfncanvas/internal/platform/redis"
)

func bindAuthHTTP(store *gorm.DB, authApp authapp.Service) authhandler.Endpoints {
	return authhandler.Endpoints{
		UserFromContext: userssvc.UserFromContext,
		AuthUseCases: authhandler.AuthUseCases{
			RegisterAccount:         authApp.RegisterAccount,
			LoginByPassword:         authApp.LoginByPassword,
			AdminLoginByPassword:    authApp.AdminLoginByPassword,
			GuestUser:               authapp.GuestUser,
			DeleteUser:              authApp.DeleteUser,
			RevokeUserSessions:      authApp.RevokeUserSessions,
			AdminRevokeUserSessions: authApp.AdminRevokeUserSessions,
		},
		AuthSecurityUseCases: authhandler.AuthSecurityUseCases{
			SendSmsCodeToBoundUser: authApp.SendSmsCodeToBoundUser,
			SessionIDFromToken:     authapp.SessionIDFromToken,
			SetupPassword:          authApp.SetupPassword,
			BindPhone:              authApp.BindPhone,
			DeleteAccount:          authApp.DeleteAccount,
			UpdateProfile:          authApp.UpdateProfile,
			ListSessions: func(ctx context.Context, userID string, currentSessionID string) ([]authdto.SessionView, error) {
				return authsvc.ListSessions(store, ctx, userID, currentSessionID)
			},
			RevokeSession: func(ctx context.Context, redisManager *redis.Manager, userID string, sessionID string) error {
				return authsvc.RevokeSession(store, ctx, redisManager, userID, sessionID)
			},
			RevokeUserSessions: authApp.RevokeUserSessions,
		},
		AuthSmsUseCases: authhandler.AuthSmsUseCases{
			ValidVerificationScene:  authdto.ValidVerificationScene,
			VerifySmsAndIssueTicket: authApp.VerifySmsAndIssueTicket,
			SendSmsCode:             authApp.SendSmsCode,
			LoginBySms:              authApp.LoginBySms,
			ResetPassword:           authApp.ResetPassword,
			RefreshSession:          authApp.RefreshSession,
			SessionIDFromToken:      authapp.SessionIDFromToken,
			ResolveRefreshSessionID: authApp.SessionIDByRefreshToken,
			LogoutSession: func(ctx context.Context, redisManager *redis.Manager, sessionID string) error {
				return authsvc.LogoutSession(store, ctx, redisManager, sessionID)
			},
			SmsSendRecordByRequestID: func(requestID string) (authdto.SmsSendRecord, bool, error) {
				return authsvc.SmsSendRecordByRequestID(store, requestID)
			},
			LoginByPassword: authApp.LoginByPassword,
		},
	}
}
