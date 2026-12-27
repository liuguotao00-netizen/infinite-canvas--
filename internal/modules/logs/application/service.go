package application

import (
	"context"
	"time"

	"gorm.io/gorm"

	logsdto "mfncanvas/internal/modules/logs/dto"
	settingssvc "mfncanvas/internal/modules/settings/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// Actor 是日志管理端用例需要的操作者投影。
type Actor = userprincipal.Actor

// UserInfo 是日志展示需要的用户账号字段。
type UserInfo struct {
	Username string
}

// BillingOrderInfo 是日志展示需要的账单状态快照。
type BillingOrderInfo struct {
	UserID                     string
	ChannelID                  string
	Status                     string
	ReservedAmountMicrocredits int64
	ActualAmountMicrocredits   int64
}

// TaskInfo 是日志装饰/生成快照/失败补写需要的任务投影。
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

// AnalyticsQuery 是日志分析筛选条件的外部输入。
type AnalyticsQuery struct {
	From       string
	To         string
	TZ         string
	UserID     string
	Model      string
	ChannelID  string
	Capability string
}

// APICallLogQuery 是管理端请求日志分页/导出查询。
type APICallLogQuery struct {
	AnalyticsQuery AnalyticsQuery
	RecordType     string
	Keyword        string
	SearchBody     bool
	Status         string
	IDs            []string
	Page           int
	PageSize       int
}

// Deps 是 logs 域通过 bootstrap 注入的跨模块能力；只接收窄 DTO/函数值，不跨模块引用 model/repository。
type Deps struct {
	UserFromContext                func(ctx context.Context) (Actor, bool)
	NormalizeAnalyticsFilter       func(q AnalyticsQuery) logsdto.AnalyticsFilter
	ProviderRequestKindFromContext func(ctx context.Context) string
	HistoricalChannelNames         func(store *gorm.DB) (map[string]string, error)
	UserDirectory                  func(store *gorm.DB) *gorm.DB
	ChannelDirectory               func(store *gorm.DB) *gorm.DB
	UsersByIDs                     func(store *gorm.DB, ids []string) (map[string]UserInfo, error)
	BillingOrdersByIDs             func(store *gorm.DB, ids []string) (map[string]BillingOrderInfo, error)
	TaskSnapshotsByIDs             func(store *gorm.DB, ids []string) ([]TaskInfo, error)
	TaskSnapshotByID               func(store *gorm.DB, id string) (*TaskInfo, error)
	ResourcesByIDs                 func(store *gorm.DB, ids []string) ([]storagedto.Resource, error)
	ResourceForUser                func(store *gorm.DB, userID, id string) (storagedto.Resource, error)
	ResourceIDFromReference        func(ref string) string
	PriceTiers                     func(store *gorm.DB, channelID, modelKey string) ([]PriceTier, error)
	ParseTaskInputMap              func(raw string) map[string]any
	ClassifyTaskError              func(err error) TaskErrorInfo
	ProtocolAnalyticsMeta          func(providerID, digest, bindingJSON string) ProtocolMeta
	CapabilityFromTaskType         func(taskType string) string
	ReleaseUnreferencedResources   func(ctx context.Context, userID string, resourceIDs []string) error
	Metrics                        *observability.Metrics
}

// Service 承载 API 请求日志写入、装饰、查询导出与失败补写等 logs 域用例。
type Service struct {
	store *gorm.DB
	deps  Deps
}

func New(store *gorm.DB, deps Deps) Service {
	return Service{store: store, deps: deps}
}

// WithReleaseUnreferencedResources 返回绑定脱引资源回收回调的服务浅拷贝。
func (svc Service) WithReleaseUnreferencedResources(fn func(ctx context.Context, userID string, resourceIDs []string) error) Service {
	svc.deps.ReleaseUnreferencedResources = fn
	return svc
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

func (svc Service) requireTaskInputMap(raw string) map[string]any {
	if svc.deps.ParseTaskInputMap == nil {
		return map[string]any{}
	}
	return svc.deps.ParseTaskInputMap(raw)
}

func (svc Service) normalizeAnalyticsFilter(query AnalyticsQuery) logsdto.AnalyticsFilter {
	if svc.deps.NormalizeAnalyticsFilter == nil {
		return logsdto.AnalyticsFilter{From: time.Now().UTC().AddDate(0, 0, -30), To: time.Now().UTC().AddDate(0, 0, 1)}
	}
	return svc.deps.NormalizeAnalyticsFilter(query)
}
