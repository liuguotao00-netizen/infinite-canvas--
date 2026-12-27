package application

import (
	"context"
	"log/slog"
	"time"

	"gorm.io/gorm"

	authsvc "mfncanvas/internal/modules/auth/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	platformredis "mfncanvas/internal/platform/redis"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// PublicUserGroup / AuthUser / AuthSession 复用共享与用户域权威 DTO。
type PublicUserGroup = userprincipal.PublicUserGroup
type AuthUser = userprincipal.AuthUser
type AuthSession = usersdto.AuthSession

// Deps 是认证域通过 bootstrap 注入的下游能力，避免 auth 反向依赖 billing/payment 等模块。
type Deps struct {
	// Credits 返回用户可用积分（由 billing 模块的算力账户投影提供，失败必须显式返回）。
	Credits func(store *gorm.DB, userID string) (float64, error)
	// UserGroup 返回用户当前生效的公开用户组/会员到期时间。
	UserGroup func(store *gorm.DB, userID string) (PublicUserGroup, error)
	// EnsureSignupBonus 在注册成功后发放注册赠送积分（由 billing 模块提供）。
	EnsureSignupBonus func(store *gorm.DB, userID string) error
	// PurgeUserDataTx 在删除/注销账号的同一事务内级联清理附属模块数据（如 Agent 全部表与长期记忆），
	// 返回需要在提交后通知停止的运行身份（Run ID）。
	PurgeUserDataTx func(ctx context.Context, tx *gorm.DB, userID string) ([]string, error)
	// SuspendUserRunsTx 在停用账号的同一事务内取消该用户活跃 Agent Run，返回需要提交后通知停止的 Run ID。
	SuspendUserRunsTx func(ctx context.Context, tx *gorm.DB, userID string) ([]string, error)
	// StopUserRuns 在事务提交后通知停止捕获的运行进程；失败不回滚已提交的账号变更，由恢复与入口复核收敛。
	StopUserRuns func(ctx context.Context, userID string, runIDs []string) error
	// LoginLockFailClosed 可选覆盖登录失败锁定检查在 Redis 故障时的降级策略；为 nil 时生产默认 fail-closed。
	LoginLockFailClosed *bool
}

// Service 承载认证、会话与短信验证码用例；数据库连接与下游能力由 bootstrap 注入。
type Service struct {
	store *gorm.DB
	deps  Deps
}

func New(store *gorm.DB, deps Deps) Service {
	return Service{store: store, deps: deps}
}

func defaultPublicUserGroup() PublicUserGroup {
	return PublicUserGroup{Code: userssvc.DefaultUserGroupCode, Name: "默认组", BadgeStyle: "none", RatioBasisPoints: 10000}
}

func (svc Service) ensureSignupBonus(store *gorm.DB, userID string) error {
	if svc.deps.EnsureSignupBonus == nil {
		return nil
	}
	return svc.deps.EnsureSignupBonus(store, userID)
}

// stopUserRuns 在账号变更事务提交后通知停止捕获的 Agent 运行进程；
// 通知失败不回滚已提交的账号状态，入口复核与恢复 worker 会继续阻止停用主体的副作用。
func (svc Service) stopUserRuns(ctx context.Context, userID string, runIDs []string) {
	if svc.deps.StopUserRuns == nil || len(runIDs) == 0 {
		return
	}
	if err := svc.deps.StopUserRuns(ctx, userID, runIDs); err != nil {
		slog.Warn("stop user agent runs failed", "user_id", userID, "run_count", len(runIDs), "err", err)
	}
}

// postCommitContext 为事务提交后的清理/停止通知提供不受请求取消影响的短时上下文；
// 账号变更已提交，通知失败只记录告警并由数据库权威状态兜底，不能向调用方报告成未提交。
func postCommitContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		return context.WithTimeout(context.Background(), 10*time.Second)
	}
	return context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
}

// clearSessionCacheAfterCommit 在账号变更提交后清理会话缓存。
// Redis 仅作正向缓存加速，权威会话状态始终以数据库为准；清理失败记录告警并降级到每次请求校验数据库，
// 不把已提交的注销/删除误报为失败。
func (svc Service) clearSessionCacheAfterCommit(ctx context.Context, redisManager *platformredis.Manager, userID string) {
	if err := authsvc.ClearSessionCacheContext(ctx, svc.store, redisManager, userID, ""); err != nil {
		slog.Warn("clear session cache after account change failed; degraded to database-authoritative session checks", "user_id", userID, "err", err)
	}
}
