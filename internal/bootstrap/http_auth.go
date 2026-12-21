package bootstrap

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"

	gorm "gorm.io/gorm"

	context "context"

	authapp "mfncanvas/internal/modules/auth/application"
	authhandler "mfncanvas/internal/modules/auth/handler"

	authdto "mfncanvas/internal/modules/auth/dto"
	authsvc "mfncanvas/internal/modules/auth/service"

	redis "mfncanvas/internal/platform/redis"

	verifications "mfncanvas/internal/shared/verifications"
)

func bindAuthHTTP(store *gorm.DB, billing billingBindings, authApp authapp.Service) authhandler.Endpoints {
	return authhandler.Endpoints{
		UserFromContext: func(ctx context.Context) (authhandler.AuthUser, bool) {
			result0, result1 := userssvc.UserFromContext(ctx)
			return result0, result1
		},
		AuthUseCases: authhandler.AuthUseCases{
			RegisterAccount: func(ctx context.Context, redisManager *redis.Manager, username string, password string, phone string, code string, smsTicket string, agreed bool, meta authsvc.SessionMeta) (authhandler.AuthSession, error) {
				result0, result1 := authApp.RegisterAccount(ctx, redisManager, username, password, phone, code, smsTicket, agreed, meta)
				return toAuthHandlerAuthSessionFromApp(result0), result1
			},
			LoginByPassword: func(ctx context.Context, redisManager *redis.Manager, username string, password string, meta authsvc.SessionMeta) (authhandler.AuthSession, error) {
				result0, result1 := authApp.LoginByPassword(ctx, redisManager, username, password, meta)
				return toAuthHandlerAuthSessionFromApp(result0), result1
			},
			AdminLoginByPassword: func(ctx context.Context, redisManager *redis.Manager, username string, password string, meta authsvc.SessionMeta) (authhandler.AuthSession, error) {
				result0, result1 := authApp.AdminLoginByPassword(ctx, redisManager, username, password, meta)
				return toAuthHandlerAuthSessionFromApp(result0), result1
			},
			GuestUser: func() authhandler.AuthUser {
				return authapp.GuestUser()
			},
			ListAdminWalletLedger: func(q kernel.Query) (authhandler.CreditLedgerList, error) {
				result0, result1 := billingsvc.ListAdminWalletLedger(store, q)
				return toAuthCreditLedgerList(result0), result1
			},
			DeleteUser: func(ctx context.Context, redisManager *redis.Manager, actor authhandler.AuthUser, id string) error {
				return authApp.DeleteUser(ctx, redisManager, actor.ID, id)
			},
			RevokeUserSessions: authApp.RevokeUserSessions,
			AdminRevokeUserSessions: func(ctx context.Context, redisManager *redis.Manager, actor authhandler.AuthUser, userID string) error {
				return authApp.AdminRevokeUserSessions(ctx, redisManager, actor.ID, userID)
			},
		},
		AuthSecurityUseCases: authhandler.AuthSecurityUseCases{
			SendSmsCodeToBoundUser: authApp.SendSmsCodeToBoundUser,
			SessionIDFromToken:     authapp.SessionIDFromToken,
			SetupPassword:          authApp.SetupPassword,
			BindPhone:              authApp.BindPhone,
			DeleteAccount:          authApp.DeleteAccount,
			ListSessions: func(ctx context.Context, userID string, currentSessionID string) ([]authdto.SessionView, error) {
				result0, result1 := authsvc.ListSessions(store, ctx, userID, currentSessionID)
				return result0, result1
			},
			RevokeSession: func(ctx context.Context, redisManager *redis.Manager, userID string, sessionID string) error {
				return authsvc.RevokeSession(store, ctx, redisManager, userID, sessionID)
			},
			RevokeUserSessions: authApp.RevokeUserSessions,
		},
		AuthSmsUseCases: authhandler.AuthSmsUseCases{
			ValidVerificationScene: func(scene verifications.VerificationScene) bool {
				result0 := authdto.ValidVerificationScene(scene)
				return result0
			},
			VerifySmsAndIssueTicket: authApp.VerifySmsAndIssueTicket,
			SendSmsCode:             authApp.SendSmsCode,
			LoginBySms: func(ctx context.Context, redisManager *redis.Manager, phone string, code string, meta authsvc.SessionMeta) (authhandler.AuthSession, error) {
				result0, result1 := authApp.LoginBySms(ctx, redisManager, phone, code, meta)
				return toAuthHandlerAuthSessionFromApp(result0), result1
			},
			ResetPassword: authApp.ResetPassword,
			RefreshSession: func(ctx context.Context, redisManager *redis.Manager, refreshToken string, meta authsvc.SessionMeta) (authhandler.AuthSession, error) {
				result0, result1 := authApp.RefreshSession(ctx, redisManager, refreshToken, meta)
				return toAuthHandlerAuthSessionFromApp(result0), result1
			},
			SessionIDFromToken:      authapp.SessionIDFromToken,
			ResolveRefreshSessionID: authApp.SessionIDByRefreshToken,
			LogoutSession: func(ctx context.Context, redisManager *redis.Manager, sessionID string) error {
				return authsvc.LogoutSession(store, ctx, redisManager, sessionID)
			},
			SmsSendRecordByRequestID: func(requestID string) (authdto.SmsSendRecord, bool, error) {
				return authsvc.SmsSendRecordByRequestID(store, requestID)
			},
			LoginByPassword: func(ctx context.Context, redisManager *redis.Manager, username string, password string, meta authsvc.SessionMeta) (authhandler.AuthSession, error) {
				result0, result1 := authApp.LoginByPassword(ctx, redisManager, username, password, meta)
				return toAuthHandlerAuthSessionFromApp(result0), result1
			},
		},
	}
}

func toAuthCreditLedgerList(v billingdto.CreditLedgerList) authhandler.CreditLedgerList {
	return authhandler.CreditLedgerList{
		Items: projectSlice(v.Items, func(value billingdto.CreditLedgerEntry) authhandler.CreditLedgerEntry {
			return toAuthCreditLedgerEntry(value)
		}),
		Total: v.Total,
	}
}

func toAuthCreditLedgerEntry(v billingdto.CreditLedgerEntry) authhandler.CreditLedgerEntry {
	return authhandler.CreditLedgerEntry{
		ID:                         v.ID,
		AccountID:                  v.AccountID,
		UserID:                     v.UserID,
		TeamID:                     v.TeamID,
		MembershipID:               v.MembershipID,
		TransferID:                 v.TransferID,
		Type:                       authhandler.CreditLedgerType(v.Type),
		AmountMicrocredits:         v.AmountMicrocredits,
		AvailableDeltaMicrocredits: v.AvailableDeltaMicrocredits,
		ReservedDeltaMicrocredits:  v.ReservedDeltaMicrocredits,
		AvailableAfterMicrocredits: v.AvailableAfterMicrocredits,
		ReservedAfterMicrocredits:  v.ReservedAfterMicrocredits,
		BillingOrderID:             v.BillingOrderID,
		PaymentOrderID:             v.PaymentOrderID,
		RedeemCodeID:               v.RedeemCodeID,
		ActorUserID:                v.ActorUserID,
		Model:                      v.Model,
		ChannelID:                  v.ChannelID,
		Scene:                      v.Scene,
		Pool:                       v.Pool,
		ReferenceKey:               v.ReferenceKey,
		Note:                       v.Note,
		CreatedAt:                  v.CreatedAt,
		Amount:                     v.Amount,
		Balance:                    v.Balance,
		BalanceMicrocredits:        v.BalanceMicrocredits,
		UserDisplayName:            v.UserDisplayName,
		BillingStatus:              v.BillingStatus,
		ReservedMicrocredits:       v.ReservedMicrocredits,
		ChargedMicrocredits:        v.ChargedMicrocredits,
		RefundedMicrocredits:       v.RefundedMicrocredits,
	}
}
