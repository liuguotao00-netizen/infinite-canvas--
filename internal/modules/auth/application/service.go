package application

import (
	"gorm.io/gorm"

	userssvc "mfncanvas/internal/modules/users/service"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// PublicUserGroup / AuthUser 复用共享唯一登录用户 DTO。
type PublicUserGroup = userprincipal.PublicUserGroup
type AuthUser = userprincipal.AuthUser

// AuthSession 是登录/刷新返回的会话信息。
type AuthSession struct {
	Token        string
	RefreshToken string
	ExpiresIn    int64
	User         AuthUser
}

// Deps 是认证域通过 bootstrap 注入的下游能力，避免 auth 反向依赖 billing/payment 等模块。
type Deps struct {
	// Credits 返回用户可用积分（由 billing 模块的算力账户投影提供，失败必须显式返回）。
	Credits func(store *gorm.DB, userID string) (float64, error)
	// UserGroup 返回用户当前生效的公开用户组/会员到期时间。
	UserGroup func(store *gorm.DB, userID string) (PublicUserGroup, error)
	// EnsureSignupBonus 在注册成功后发放注册赠送积分（由 billing 模块提供）。
	EnsureSignupBonus func(store *gorm.DB, userID string) error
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
