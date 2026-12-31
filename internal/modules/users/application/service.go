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
	CanvasBytes                               func(tx *gorm.DB, userID string) (int64, error)
	CanvasProjects                            func(store *gorm.DB, ownerKey string) ([]json.RawMessage, error)
	OwnerKey                                  func(ctx context.Context) (string, error)
	ActiveMembership                          func(store *gorm.DB, userID string, now time.Time) (groupCode, endsAt string, ok bool, err error)
	CountMembershipProductsByGroup            func(store *gorm.DB, groupCode string) (int64, error)
	CountActiveMembershipPaymentOrdersByGroup func(store *gorm.DB, groupCode string, now time.Time) (int64, error)
	NormalizeChannelAPIFormat                 func(value string) string
	AdminCreditAccount                        func(store *gorm.DB, userID string) (usersdto.AdminCreditAccount, error)
	// BatchAdminCreditAccounts 批量查询一页用户的算力账户投影，消除 AdminListUsers 列表 N+1。
	BatchAdminCreditAccounts func(store *gorm.DB, userIDs []string) (map[string]usersdto.AdminCreditAccount, error)
	// RevokeUserSessions 在调用方事务内撤销会话记录，不清理缓存。
	RevokeUserSessions func(ctx context.Context, store *gorm.DB, userID string) error
	// ClearSessionCache 在事务提交后失效会话缓存；Redis 故障必须返回错误。
	ClearSessionCache func(ctx context.Context, userID string) error
	// SuspendUserRunsTx 在停用用户同一事务内取消该用户活跃 Agent Run，返回需要提交后停止的 Run ID。
	SuspendUserRunsTx func(ctx context.Context, store *gorm.DB, userID string) ([]string, error)
	// StopUserRuns 在事务提交后通知停止捕获的运行进程；失败不回滚已提交的停用状态，由恢复与入口复核收敛。
	StopUserRuns func(ctx context.Context, userID string, runIDs []string) error
	// AssetMutationLock 获取与画布写共用的账号级写锁（owner → 素材 → 画布 固定顺序）。
	AssetMutationLock func(tx *gorm.DB, userID string) error
	// AssetUseGuard 在同一事务内检查素材是否被画布引用；命中返回冲突摘要。
	AssetUseGuard func(tx *gorm.DB, userID string, checks []AssetUseCheck) ([]AssetUseConflict, error)
	// ActiveTaskResourceIDsTx 在同一事务内检查候选资源是否仍被当前用户的在途生成任务引用；
	// 强删素材时仍必须保护在途任务，避免进行中的生成任务读取失效资源。
	ActiveTaskResourceIDsTx func(tx *gorm.DB, userID string, resourceIDs []string) ([]string, error)
	// ReleaseUnreferencedResources 在角色卡、商品卡或个人音色更新/删除事务提交后异步或同步复核并回收脱引资源。
	ReleaseUnreferencedResources func(ctx context.Context, userID string, resourceIDs []string)
}

// AssetUseCheck 是一次素材变更需要反向校验的画布引用范围。
type AssetUseCheck struct {
	AssetID      string   `json:"assetId"`
	ResourceIDs  []string `json:"resourceIds"`
	CheckHistory bool     `json:"checkHistory"`
}

// AssetUseConflict 描述素材被哪些画布引用（区分主媒体、历史与预览作用域）。
type AssetUseConflict struct {
	AssetID   string   `json:"assetId"`
	CanvasIDs []string `json:"canvasIds"`
	NodeIDs   []string `json:"nodeIds,omitempty"`
	Scopes    []string `json:"scopes"`
}

// Service 承载用户素材配额、用户配置、工作区快照与用户组用例。
type Service struct {
	store *gorm.DB
	deps  Deps
}

func New(store *gorm.DB, deps Deps) Service {
	return Service{store: store, deps: deps}
}
