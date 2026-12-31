package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	storageMod "mfncanvas/internal/modules/storage"
	storagedto "mfncanvas/internal/modules/storage/dto"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/outbound"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// SettingsGateway 是 storage 访问 settings 模块的窄端口：
// 仅保留运行时策略只读投影；存储配置读写/加密/票据已完全归属 storage 自有表与实现。
type SettingsGateway interface {
	LoadRuntimePolicy(store *gorm.DB) (storagedto.RuntimePolicy, error)
}

// Actor 是 storage 服务所需的登录身份最小投影。
type Actor = userprincipal.Actor

const (
	storageRoleAdmin = "admin"
	storageRoleGuest = "guest"
)

// UserInfo 是 users 模块公开查询的用户投影。
type UserInfo struct {
	ID              string
	Username        string
	Role            string
	UserGroup       string
	MembershipUntil string
}

// UserStorageMembership 复用 storage_usage.go 中的会员状态契约。
type UserStorageMembership = UserStorageUsageMembership

// UserDirectory 是 users 模块用户查询/上下文端口。
type UserDirectory interface {
	UserFromContext(ctx context.Context) (Actor, bool)
	UserByID(id string) (UserInfo, bool, error)
	UsersByIDs(ids []string) (map[string]UserInfo, error)
	UserIDsByKeyword(keyword string) ([]string, error)
}

// UserStorageProfile 是 users/billing 模块提供给存储用量接口的窄端口。
type UserStorageProfile interface {
	Membership(userID string) (UserStorageMembership, error)
	CreditAccountPublic(userID string) (storagedto.CreditAccountPublic, error)
}

// ReferenceLookup 跨模块校验资源是否仍被业务引用（logs/generation/users/canvas 聚合注入）。
// 传入 tx 时所有查询必须复用该事务连接，保证与回收决策处于同一事务快照与锁范围。
type ReferenceLookup interface {
	ListReferences(tx *gorm.DB, resourceID string) ([]storagedto.StorageObjectRef, error)
}

// BatchReferenceLookup 支持按资源 ID 批次单次 IN 查询结构化引用，消除持锁事务内逐资源循环查表。
type BatchReferenceLookup interface {
	ListReferencesBatch(tx *gorm.DB, resourceIDs []string) (map[string][]storagedto.StorageObjectRef, error)
}

// BlockedReferenceLookup 使用单一 SQL EXISTS 精确判定哪些资源仍存在阻断性引用，不受条数截断影响。
type BlockedReferenceLookup interface {
	BlockedResourceIDs(tx *gorm.DB, resourceIDs []string) (map[string]bool, error)
}

// MediaTaskAdmission 是媒体任务创建预检需要的跨域计数端口（users/generation 公开计数）。
// 传入 store/tx 时必须严格复用调用方事务连接，避免单连接池下事务内自死锁。
type MediaTaskAdmission interface {
	AssetCount(store *gorm.DB, userID string) (int64, error)
	TaskCount(store *gorm.DB, userID string) (int64, error)
	TaskBytes(store *gorm.DB, userID string) (int64, error)
}

// ServiceDeps 是 storage Service 的显式依赖；Store 由构造函数单独注入。
type ServiceDeps struct {
	Settings         SettingsGateway
	Users            UserDirectory
	Profile          UserStorageProfile
	References       ReferenceLookup
	Runtime          *storageMod.Runtime
	UsageQuery       UsageQuery
	ProbeStoredMedia func(resource *storagedto.Resource, data []byte, sourcePath string)
	PrepareFFmpeg    func(ctx context.Context) (string, error)
	GoAsync          func(func(context.Context))
	Metrics          *observability.Metrics
	OutboundPool     *outbound.Pool
	RefreshCapacity  func()
	WriteAccess      WriteAccess
	Admission        MediaTaskAdmission
	// IsResourceReferencedByOtherModules 可选的跨模块活跃引用兜底校验器：
	// 在回收创建满 24h 且 resource_references 为空的 ready 孤儿资源时，于同事务复核是否仍被其他业务表引用。
	IsResourceReferencedByOtherModules func(tx *gorm.DB, resourceIDs []string) (map[string]bool, error)
}

// Service 承接存储业务用例（配置/资源/上传/配额/授权/补传），不直接跨模块读仓储或模型。
type Service struct {
	store *gorm.DB
	deps  ServiceDeps
}

func NewService(store *gorm.DB, deps ServiceDeps) Service {
	if deps.Runtime == nil {
		deps.Runtime = storageMod.NewRuntime()
	}
	return Service{store: store, deps: deps}
}

// WithStore 返回绑定到指定连接/事务的服务副本，供调用方沿用当前事务。
func (svc Service) WithStore(store *gorm.DB) Service {
	if store == nil {
		return svc
	}
	svc.store = store
	return svc
}

// WithContext 返回绑定请求上下文的服务副本，确保客户端断连或超时后及时取消在途 SQL。
func (svc Service) WithContext(ctx context.Context) Service {
	if svc.store == nil || ctx == nil {
		return svc
	}
	svc.store = svc.store.WithContext(ctx)
	return svc
}

func (svc Service) runtime() *storageMod.Runtime {
	if svc.deps.Runtime == nil {
		return storageMod.NewRuntime()
	}
	return svc.deps.Runtime
}

func (svc Service) runAsync(fn func(context.Context)) {
	if svc.deps.GoAsync != nil {
		svc.deps.GoAsync(fn)
		return
	}
	ctx, cancel := kernel.BoundedContext(2 * time.Minute)
	defer cancel()
	fn(ctx)
}

func requireStorageAdmin(actor Actor) error {
	if actor.Role != storageRoleAdmin {
		return kernel.Forbidden("权限不足")
	}
	return nil
}

// RequireStorageWritable 是存储写准入的统一公开入口：优先使用注入的 WriteAccess，
// 未注入时复用 Service 自身的用量缓存计算，避免装配期出现服务互指环。
func (svc Service) RequireStorageWritable(userID string) error {
	if svc.deps.WriteAccess != nil {
		return svc.deps.WriteAccess.RequireStorageWritable(userID)
	}
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	usage, err := svc.CachedAccountFileStorageUsage(userID)
	if err != nil {
		return err
	}
	return RequireStorageUsageWritable(usage)
}

func (svc Service) requireStorageWritable(userID string) error {
	return svc.RequireStorageWritable(userID)
}

// RequireStorageWritableInTx 在调用方事务 tx 内校验账号是否只读，
// 严格复用 tx 避免在事务内访问外层连接池引发连接池自死锁或事务快照撕裂；
// tx 为 nil 时直接返回错误，绝不静默回退外层 svc.store。
func (svc Service) RequireStorageWritableInTx(tx *gorm.DB, userID string) error {
	if tx == nil {
		return errors.New("校验存储写准入缺少事务连接")
	}
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	usage, err := svc.WithStore(tx).CachedAccountFileStorageUsage(userID)
	if err != nil {
		return err
	}
	return RequireStorageUsageWritable(usage)
}
