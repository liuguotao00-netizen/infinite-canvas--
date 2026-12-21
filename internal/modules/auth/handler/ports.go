package auth

import (
	context "context"
	authdto "mfncanvas/internal/modules/auth/dto"
	authsvc "mfncanvas/internal/modules/auth/service"
	kernel "mfncanvas/internal/platform/kernel"
	redis "mfncanvas/internal/platform/redis"
	verifications "mfncanvas/internal/shared/verifications"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	UserFromContext      func(ctx context.Context) (AuthUser, bool)
	AuthUseCases         AuthUseCases
	AuthSecurityUseCases AuthSecurityUseCases
	AuthSmsUseCases      AuthSmsUseCases
}

type AuthUseCases struct {
	RegisterAccount         func(ctx context.Context, redisManager *redis.Manager, username string, password string, phone string, code string, smsTicket string, agreed bool, meta authsvc.SessionMeta) (AuthSession, error)
	LoginByPassword         func(ctx context.Context, redisManager *redis.Manager, username string, password string, meta authsvc.SessionMeta) (AuthSession, error)
	AdminLoginByPassword    func(ctx context.Context, redisManager *redis.Manager, username string, password string, meta authsvc.SessionMeta) (AuthSession, error)
	GuestUser               func() AuthUser
	ListAdminWalletLedger   func(q kernel.Query) (CreditLedgerList, error)
	DeleteUser              func(ctx context.Context, redisManager *redis.Manager, actor AuthUser, id string) error
	RevokeUserSessions      func(ctx context.Context, redisManager *redis.Manager, userID string, exceptSessionID string) error
	AdminRevokeUserSessions func(ctx context.Context, redisManager *redis.Manager, actor AuthUser, userID string) error
}

type AuthSecurityUseCases struct {
	SendSmsCodeToBoundUser func(ctx context.Context, redisManager *redis.Manager, userID string, scene verifications.VerificationScene, captchaID string, captchaCode string, meta authsvc.SessionMeta) (requestID string, retryAfter int, err error)
	SessionIDFromToken     func(tokenText string) (string, bool)
	SetupPassword          func(ctx context.Context, redisManager *redis.Manager, userID string, password string, currentPassword string, keepSessionID string) error
	BindPhone              func(ctx context.Context, redisManager *redis.Manager, userID string, newPhone string, newCode string, oldCode string) error
	DeleteAccount          func(ctx context.Context, redisManager *redis.Manager, userID string, code string) error
	ListSessions           func(ctx context.Context, userID string, currentSessionID string) ([]authdto.SessionView, error)
	RevokeSession          func(ctx context.Context, redisManager *redis.Manager, userID string, sessionID string) error
	RevokeUserSessions     func(ctx context.Context, redisManager *redis.Manager, userID string, exceptSessionID string) error
}

type AuthSmsUseCases struct {
	ValidVerificationScene   func(scene verifications.VerificationScene) bool
	VerifySmsAndIssueTicket  func(ctx context.Context, redisManager *redis.Manager, scene verifications.VerificationScene, phone string, code string, meta authsvc.SessionMeta) (string, int, error)
	SendSmsCode              func(ctx context.Context, redisManager *redis.Manager, scene verifications.VerificationScene, phone string, captchaID string, captchaCode string, meta authsvc.SessionMeta) (requestID string, retryAfter int, err error)
	LoginBySms               func(ctx context.Context, redisManager *redis.Manager, phone string, code string, meta authsvc.SessionMeta) (AuthSession, error)
	ResetPassword            func(ctx context.Context, redisManager *redis.Manager, phone string, code string, smsTicket string, newPassword string, meta authsvc.SessionMeta) error
	RefreshSession           func(ctx context.Context, redisManager *redis.Manager, refreshToken string, meta authsvc.SessionMeta) (AuthSession, error)
	SessionIDFromToken       func(tokenText string) (string, bool)
	ResolveRefreshSessionID  func(refreshToken string) (string, bool, error)
	LogoutSession            func(ctx context.Context, redisManager *redis.Manager, sessionID string) error
	SmsSendRecordByRequestID func(requestID string) (authdto.SmsSendRecord, bool, error)
	LoginByPassword          func(ctx context.Context, redisManager *redis.Manager, username string, password string, meta authsvc.SessionMeta) (AuthSession, error)
}
