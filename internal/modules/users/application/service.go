package application

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/gorm"

	settingssvc "mfncanvas/internal/modules/settings/service"
	storageMod "mfncanvas/internal/modules/storage"
	usersdto "mfncanvas/internal/modules/users/dto"
)

// Deps 是 users 域通过 bootstrap 注入的跨模块能力；跨域操作均以函数值或公开 DTO 表达。
type Deps struct {
	Storage                                   *storageMod.Runtime
	RequireStorageWritable                    func(userID string) error
	RuntimePolicy                             func(store *gorm.DB) (settingssvc.RuntimeResourcePolicy, error)
	CanvasBytes                               func(store, tx *gorm.DB, userID string) (int64, error)
	CanvasProjects                            func(store *gorm.DB, ownerKey string) ([]json.RawMessage, error)
	OwnerKey                                  func(ctx context.Context) (string, error)
	ActiveMembership                          func(store *gorm.DB, userID string, now time.Time) (groupCode, endsAt string, ok bool)
	CountMembershipProductsByGroup            func(store *gorm.DB, groupCode string) (int64, error)
	CountActiveMembershipPaymentOrdersByGroup func(store *gorm.DB, groupCode string, now time.Time) (int64, error)
	NormalizeChannelAPIFormat                 func(value string) string
	AdminCreditAccount                        func(store *gorm.DB, userID string) (usersdto.AdminCreditAccount, error)
	// RevokeUserSessions 在调用方事务内撤销会话记录，不清理缓存。
	RevokeUserSessions func(ctx context.Context, store *gorm.DB, userID string) error
	// ClearSessionCache 在事务提交后失效会话缓存；Redis 故障必须返回错误。
	ClearSessionCache func(ctx context.Context, userID string) error
}

// Service 承载用户素材配额、用户配置、工作区快照与用户组用例。
type Service struct {
	store *gorm.DB
	deps  Deps
}

func New(store *gorm.DB, deps Deps) Service {
	return Service{store: store, deps: deps}
}
