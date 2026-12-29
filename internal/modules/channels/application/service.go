package application

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"gorm.io/gorm"

	channelsmod "mfncanvas/internal/modules/channels"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/outbound"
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
	CircuitBreaker *channelssvc.RouteCircuitBreaker

	// ProviderDiscovery 用于模型目录插件扩展；nil 表示不启用厂商扩展。
	ProviderDiscovery func(baseURL, apiFormat string, headers map[string]string) []PluginCatalogModel

	// ProtocolRegistry 返回当前生效的协议注册表。
	ProtocolRegistry func() (*protocol.Registry, error)
	// PluginProtocolCatalog 返回 admin 视角已安装协议目录。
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
	// ApplyProtocolAuth 对声明式协议鉴权（Bearer/Header/Query/SigV4/TC3）进行请求签名。
	ApplyProtocolAuth func(req *http.Request, config channelssvc.ProtocolChannelConfig, auth protocol.ManifestAuth) error
	// RequestProtocolRecords 返回插件运行时中的声明式协议快照（由 pluginruntime/admin 适配）。
	RequestProtocolRecords func() []RequestProtocolRecord
	// PublishDeclarativeProtocol 发布声明式请求协议新版本。
	PublishDeclarativeProtocol func(actorID, id, expectedSHA256 string, build func(nextVersion string) ([]byte, error)) (PublishedRequestProtocol, error)
	// ActiveChannelModelTasks 统计仍被排队/运行中任务占用的渠道模型数（可选注入；为空时仓储层兜底查询 tasks 表）。
	ActiveChannelModelTasks func(tx *gorm.DB, ids []string) (int64, error)
	// VideoModelPresets 返回官方视频能力预设目录（bootstrap 构造一次并注入，查询返回深拷贝）。
	VideoModelPresets *channelssvc.PresetCatalog
}

// PluginCatalogModel 是厂商模型目录扩展条目投影。
type PluginCatalogModel struct {
	ID                     string
	DisplayName            string
	ModelType              string
	SupportedEndpointTypes []string
}

// Service 承载渠道、渠道模型、模型目录、逻辑模型与能力合同的全部用例。
type Service struct {
	store                     *gorm.DB
	deps                      Deps
	catalog                   *channelsmod.Catalog[channelssvc.RouteSnapshot]
	breaker                   *channelssvc.RouteCircuitBreaker
	presets                   *channelssvc.PresetCatalog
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

// WithContext 返回绑定请求上下文的服务副本，确保客户端断连或超时后及时取消在途 SQL。
func (svc Service) WithContext(ctx context.Context) Service {
	if svc.store == nil || ctx == nil {
		return svc
	}
	svc.store = svc.store.WithContext(ctx)
	return svc
}

func New(store *gorm.DB, deps Deps) Service {
	catalog := deps.Catalog
	if catalog == nil {
		catalog = &channelsmod.Catalog[channelssvc.RouteSnapshot]{}
	}
	health := deps.Health
	if health == nil {
		health = &channelsmod.Health{}
	}
	deps.Health = health
	breaker := deps.CircuitBreaker
	if breaker == nil {
		breaker = channelssvc.NewRouteCircuitBreaker(nil)
	}
	deps.CircuitBreaker = breaker
	presets := deps.VideoModelPresets
	if presets == nil {
		parsed, err := channelssvc.NewPresetCatalog()
		if err != nil {
			panic(err)
		}
		presets = parsed
	}
	return Service{store: store, deps: deps, catalog: catalog, breaker: breaker, presets: presets}
}

func (svc Service) defaultCapabilityConfigForProtocol(protocol, capability, modelKey string) *channelssvc.ModelCapabilityConfig {
	return channelssvc.DefaultModelCapabilityConfigForProtocolWithCatalog(svc.presets, protocol, capability, modelKey)
}

func (svc Service) prepareCapabilityConfigForSave(capability, protocol, modelKey string, input json.RawMessage) (json.RawMessage, error) {
	return channelssvc.PrepareCapabilityConfigForSaveWithCatalog(svc.presets, capability, protocol, modelKey, input)
}

// ChannelModel 重新导出渠道模型以便测试与装配层构造输入。
type ChannelModel = channelsdto.ChannelModel

// InvalidateCatalog 清理逻辑模型路由快照缓存。
func (svc Service) InvalidateCatalog() {
	if svc.catalog != nil {
		svc.catalog.Invalidate()
	}
}
