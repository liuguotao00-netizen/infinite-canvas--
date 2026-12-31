package application

import (
	"time"

	"gorm.io/gorm"

	settingssvc "mfncanvas/internal/modules/settings/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// Actor 是日志模块客户端诊断用例需要的操作者投影。
type Actor = userprincipal.Actor

// UserInfo 是日志写入期记录操作者账号所需的窄投影。
type UserInfo struct {
	Username string
}

// BillingOrderInfo 是任务失败日志补写所需的账单渠道投影。
type BillingOrderInfo struct {
	UserID                     string
	ChannelID                  string
	Status                     string
	ReservedAmountMicrocredits int64
	ActualAmountMicrocredits   int64
}

// TaskInfo 是任务上下文日志写入与失败补写所需的任务投影。
type TaskInfo struct {
	ID                  string
	TraceID             string
	RequestID           string
	UserID              string
	Type                string
	Status              string
	MediaStage          string
	Prompt              string
	Operation           string
	Model               string
	ProviderRequestID   string
	BillingOrderID      string
	InputJSON           string
	ResultJSON          string
	ProtocolBindingJSON string
	RouteRun            int
	StartedAt           *time.Time
}

// PriceTier 是日志估算成本需要的渠道模型价格档。
type PriceTier struct {
	Enabled                          bool
	PriceConfigured                  bool
	Currency                         string
	UnitPriceMicrocredits            int64
	InputTokenPriceMicrocredits      int64
	OutputTokenPriceMicrocredits     int64
	CachedTokenPriceMicrocredits     int64
	CacheWriteTokenPriceMicrocredits int64
}

// ProtocolMeta 是任务协议埋点元数据投影。
type ProtocolMeta struct {
	PluginID      string
	PluginName    string
	PluginVersion string
	ProviderID    string
}

// TaskErrorInfo 是任务失败日志补写路径的错误分类。
type TaskErrorInfo struct {
	Path       string
	ErrorCode  string
	StatusCode int
}

// Deps 是 logs 域仅用于日志写入、成本估算与客户端诊断的最小跨模块端口；
// 管理端跨模块查询/水合/CSV 导出已整体归口顶层 admin/application.APILogs。
type Deps struct {
	ProviderRequestKindFromContext func(ctx interface{ Value(any) any }) string
	UsersByIDs                     func(store *gorm.DB, ids []string) (map[string]UserInfo, error)
	BillingOrdersByIDs             func(store *gorm.DB, ids []string) (map[string]BillingOrderInfo, error)
	ResourceIDFromReference        func(ref string) string
	PriceTiers                     func(store *gorm.DB, channelID, modelKey string) ([]PriceTier, error)
	ClassifyTaskError              func(err error) TaskErrorInfo
	ProtocolAnalyticsMeta          func(providerID, digest, bindingJSON string) ProtocolMeta
	CapabilityFromTaskType         func(taskType string) string
	Metrics                        *observability.Metrics
}

// Service 承载 API 请求日志写入、渠道健康聚合与客户端诊断等纯基础层 logs 用例。
type Service struct {
	store *gorm.DB
	deps  Deps
}

func New(store *gorm.DB, deps Deps) Service {
	return Service{store: store, deps: deps}
}

func requireAdminActor(actor Actor) error {
	if actor.Role != "admin" {
		return kernel.Forbidden("权限不足")
	}
	return nil
}

func (svc Service) requireRuntimePolicy(store *gorm.DB) (settingssvc.RuntimeResourcePolicy, error) {
	return settingssvc.ReadRuntimeResourcePolicy(store)
}
