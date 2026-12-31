package application

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/gorm"

	channelsmod "mfncanvas/internal/modules/channels"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/pluginruntime"
	"mfncanvas/internal/shared/protocol"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// Actor 是渠道应用层的最小操作者投影，避免跨模块依赖 users/model。
type Actor = userprincipal.Actor

// PluginProtocolItem 是协议插件目录的窄投影（由 admin/pluginruntime 适配注入）。
type PluginProtocolItem struct {
	ID                string
	PluginID          string
	Name              string
	Version           string
	Enabled           bool
	UnavailableReason string
	Categories        []string
	ImageParameters   []protocol.ImageParameter
	VideoModes        protocol.VideoModelModes
	VideoOutputs      map[string]protocol.VideoOutputLimit
	VideoDrafts       map[string]protocol.VideoDraftCapability
	Releases          []PluginProtocolRelease
}

// PluginProtocolRelease 是插件发行版投影。
type PluginProtocolRelease struct {
	PluginID        string
	Version         string
	Current         bool
	ImageParameters []protocol.ImageParameter
	VideoModes      protocol.VideoModelModes
	VideoOutputs    map[string]protocol.VideoOutputLimit
	VideoDrafts     map[string]protocol.VideoDraftCapability
}

// UserGroupAccess 是渠道目录/逻辑模型路由使用的用户分组权限投影。
type UserGroupAccess struct {
	UserID          string
	IsAdmin         bool
	GroupCode       string
	AllChannels     bool
	AllowedChannels map[string]bool
	MultiplierBPS   int64
	ModelOverrides  map[string]GroupModelOverride
}

// GroupModelOverride 是分组下按模型键覆盖的倍率/汇率。
type GroupModelOverride struct {
	RatioBasisPoints         int64
	PointsPerUSDMicrocredits int64
	PointsPerCNYMicrocredits int64
}

// GroupPricing 是分组计价参数投影（由 billing/users 适配注入）。
type GroupPricing struct {
	GroupCode        string
	Currency         string
	RateMicrocredits int64
	MultiplierBPS    int64
}

// QuotePriceRequest 是渠道价格报价端口入参。
type QuotePriceRequest struct {
	UserID         string
	ChannelID      string
	ModelKey       string
	PriceTierID    string
	LogicalModelID string
	PricePolicy    string
	Intent         channelssvc.ModelRequestIntent
	AdmittedConfig map[string]any
}

// Deps 是渠道应用服务通过 bootstrap 注入的跨域能力与端口。
type Deps struct {
	Pool           *outbound.Pool
	Health         *channelsmod.Health
	Catalog        *channelsmod.Catalog[channelssvc.RouteSnapshot]
	PolicyHolder   *channelssvc.RoutePolicyHolder
	CircuitBreaker *channelssvc.RouteCircuitBreaker
	RouteAffinity  *channelssvc.RouteAffinityTracker
	// Metrics 进程级 Prometheus 指标注册表（用于上报渠道熔断、密钥池枯竭与自动巡检指标）。
	Metrics *observability.Metrics

	// ProviderDiscovery 用于模型目录插件扩展；nil 表示不启用厂商扩展。
	ProviderDiscovery func(baseURL, apiFormat string, headers map[string]string) []PluginCatalogModel

	// PluginCenter 提供只读插件运行时快照与协议目录，取代对顶层 adminapp.Plugins 的反向依赖。
	PluginCenter *pluginruntime.Center
	// ProtocolRegistry 返回当前生效的协议注册表。
	ProtocolRegistry func() (*protocol.Registry, error)
	// PluginProtocolCatalog 仅作单测桩兼容；生产统一走 PluginCenter。
	PluginProtocolCatalog func(capability string) ([]PluginProtocolItem, error)
	// WorkflowPluginStatuses 返回工作流插件状态（runninghub-workflow-provider 等）。
	WorkflowPluginStatuses func(store *gorm.DB) map[string]string

	// 删除/归档前的审计写入。
	AppendAudit func(tx *gorm.DB, actorID, action, targetType, targetID, summary string, metadata map[string]any) error

	// ModelHealthAggregates 使用 PostgreSQL SQL 聚合 + 窗口函数读取模型健康统计，彻底消除全局 50,000 行截断。
	ModelHealthAggregates func(from, to time.Time, channelIDs []string) ([]channelsmod.HealthAggregate, error)
	// ModelHealthDailyAggregates 读取 7 日按 UTC 天 SQL 聚合趋势桶。
	ModelHealthDailyAggregates func(from, to time.Time, channelIDs []string) ([]channelsmod.DailyAggregate, error)

	// 目录与逻辑模型权限/计价端口。
	RequireChannelAccess   func(store *gorm.DB, userID, channelID string) error
	ResolveUserGroupAccess func(store *gorm.DB, userID string) (UserGroupAccess, error)
	GroupPricing           func(store *gorm.DB, userID, currency, modelKey string) (GroupPricing, error)
	CreditPolicyMultiplier func(store *gorm.DB, modelKey string) (int64, error)
	NormalizePriceCurrency func(currency string) (string, error)
	CombineMultipliers     func(parts ...int64) int64
	ConvertPrice           func(rateMicrocredits int64, raw int64) (int64, error)
	CreditAmount           func(unit int64, qty int64, multiplierBPS int64) (int64, error)
	// QuoteModelPrice 调用计费域统一定价（入参/结果均为窄 DTO）。
	QuoteModelPrice func(store *gorm.DB, req ModelPriceQuoteRequest) (*ModelPriceQuoteResult, error)
	// RequestProtocolRecords 返回插件运行时中的声明式协议快照（由 pluginruntime/admin 适配）。
	RequestProtocolRecords func() []RequestProtocolRecord
	// PublishDeclarativeProtocol 发布声明式请求协议新版本。
	PublishDeclarativeProtocol func(actorID, id, expectedSHA256 string, build func(nextVersion string) ([]byte, error)) (PublishedRequestProtocol, error)
	// ActiveChannelModelTasks 统计仍被排队/运行中任务占用的渠道模型数（由 bootstrap 注入，channels 仓储严禁直接查询 tasks 表）。
	ActiveChannelModelTasks func(tx *gorm.DB, ids []string) (int64, error)
	// CountActiveTasksUsingChannelKey 统计仍被在途任务（queued/running）绑定的指定渠道 API Key 数量，
	// 删除密钥前用于返回 409 Conflict 阻断，防止破坏已提交异步任务的轮询/取消凭据。
	CountActiveTasksUsingChannelKey func(store *gorm.DB, keyID string) (int64, error)
	// VideoModelPresets 返回官方视频能力预设目录（bootstrap 构造一次并注入，查询返回深拷贝）。
	VideoModelPresets *channelssvc.PresetCatalog
	// ReferencePricing 官方参考基准价目录（models.dev 缓存 + 内置多模态 SKU 目录）。
	ReferencePricing *channelssvc.ReferencePricingCatalog
}

// PluginCatalogModel 是厂商模型目录扩展条目投影。
type PluginCatalogModel struct {
	ID                     string
	DisplayName            string
	ModelType              string
	SupportedEndpointTypes []string
}

// Service 承载渠道、渠道模型、模型目录、逻辑模型与能力合同的全部用例。
// 运行期共享句柄唯一保存在 deps 中，避免 Service 与 Deps 双份重复字段。
type Service struct {
	store                     *gorm.DB
	ctx                       context.Context
	deps                      Deps
	keySelector               *channelssvc.KeySelector
	useDirectStore            bool
	suppressCatalogInvalidate bool
}

// withStore 返回绑定指定数据库连接或事务的 Service 浅拷贝；tx 为 nil 时回退默认 store。
// 当调用方显式传入独立事务/连接句柄（tx != svc.store）时，标记直连查询模式，
// 避免在已持行锁的 PostgreSQL 事务内绕回外层连接池刷新共享缓存引发连接池自死锁或快照撕裂。
func (svc Service) withStore(tx *gorm.DB) Service {
	if tx == nil {
		return svc
	}
	if tx != svc.store {
		svc.useDirectStore = true
	}
	svc.store = tx
	return svc
}

// WithContext 返回绑定请求上下文的服务副本，确保客户端断连或超时后及时取消在途 SQL 与 Redis 查找。
func (svc Service) WithContext(ctx context.Context) Service {
	if ctx == nil {
		return svc
	}
	svc.ctx = ctx
	if svc.store != nil {
		svc.store = svc.store.WithContext(ctx)
	}
	return svc
}

func (svc Service) requestContext() context.Context {
	if svc.ctx != nil {
		return svc.ctx
	}
	return context.Background()
}

// New 构造 channels 应用服务并初始化默认组件；任何目录初始化错误显式返回而非 panic。
func New(store *gorm.DB, deps Deps) (Service, error) {
	if deps.Catalog == nil {
		deps.Catalog = &channelsmod.Catalog[channelssvc.RouteSnapshot]{}
	}
	if deps.Health == nil {
		deps.Health = &channelsmod.Health{}
	}
	if deps.PolicyHolder == nil {
		if deps.CircuitBreaker != nil && deps.CircuitBreaker.PolicyHolder() != nil {
			deps.PolicyHolder = deps.CircuitBreaker.PolicyHolder()
		} else {
			deps.PolicyHolder = channelssvc.NewRoutePolicyHolder(nil)
		}
	}
	if deps.CircuitBreaker == nil {
		deps.CircuitBreaker = channelssvc.NewRouteCircuitBreakerWithPolicy(nil, deps.PolicyHolder)
	}
	if deps.RouteAffinity == nil {
		deps.RouteAffinity = channelssvc.NewRouteAffinityTracker(nil)
	}
	if deps.VideoModelPresets == nil {
		parsed, err := channelssvc.NewPresetCatalog()
		if err != nil {
			return Service{}, err
		}
		deps.VideoModelPresets = parsed
	}
	if deps.ReferencePricing == nil {
		parsed, err := channelssvc.NewReferencePricingCatalog(deps.Pool)
		if err != nil {
			return Service{}, err
		}
		deps.ReferencePricing = parsed
	}
	if deps.Metrics != nil {
		deps.CircuitBreaker.SetMetrics(deps.Metrics)
	}
	selector := channelssvc.NewKeySelector()
	if deps.Metrics != nil {
		selector.SetMetrics(deps.Metrics)
	}
	return Service{
		store:       store,
		deps:        deps,
		keySelector: selector,
	}, nil
}

// RunCircuitClearSync 订阅 Redis Pub/Sub 通道实时同步集群其他副本的渠道/密钥熔断解封事件，供 bootstrap.Lifecycle 托管。
func (svc Service) RunCircuitClearSync(ctx context.Context) error {
	if svc.deps.CircuitBreaker == nil {
		return nil
	}
	return svc.deps.CircuitBreaker.StartCircuitClearSubscriber(ctx)
}

func (svc Service) metrics() *observability.Metrics {
	if svc.deps.Metrics != nil {
		return svc.deps.Metrics
	}
	if svc.deps.CircuitBreaker != nil {
		return svc.deps.CircuitBreaker.Metrics()
	}
	return nil
}

func (svc Service) defaultCapabilityConfigForProtocol(protocol, capability, modelKey string) *channelssvc.ModelCapabilityConfig {
	return channelssvc.DefaultModelCapabilityConfigForProtocolWithCatalog(svc.deps.VideoModelPresets, protocol, capability, modelKey)
}

func (svc Service) prepareCapabilityConfigForSave(capability, protocol, modelKey string, input json.RawMessage) (json.RawMessage, error) {
	return channelssvc.PrepareCapabilityConfigForSaveWithCatalog(svc.deps.VideoModelPresets, capability, protocol, modelKey, input)
}

// ChannelModel 重新导出渠道模型以便测试与装配层构造输入。
type ChannelModel = channelsdto.ChannelModel

// InvalidateCatalog 清理逻辑模型路由快照缓存。
func (svc Service) InvalidateCatalog() {
	if svc.deps.Catalog != nil {
		svc.deps.Catalog.Invalidate()
	}
}
