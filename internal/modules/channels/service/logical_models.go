package service

import (
	channelsrepository "mfncanvas/internal/modules/channels/repository"

	channelsdto "mfncanvas/internal/modules/channels/dto"

	"errors"
	pricevalue "mfncanvas/internal/shared/pricing"

	"regexp"

	"gorm.io/gorm"
)

var LogicalModelCodePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,79}$`)

type LogicalModelRequest struct {
	ImagePricing                               *pricevalue.ImagePricing `json:"imagePricing,omitempty"`
	Code                                       string                   `json:"code"`
	Name                                       string                   `json:"name"`
	Icon                                       string                   `json:"icon"`
	Description                                string                   `json:"description"`
	Capability                                 string                   `json:"capability"`
	Enabled                                    bool                     `json:"enabled"`
	SortOrder                                  int                      `json:"sortOrder"`
	PricePolicy                                string                   `json:"pricePolicy"`
	BillingMode                                string                   `json:"billingMode"`
	UnitPriceMicrocredits                      int64                    `json:"unitPriceMicrocredits"`
	InputPriceMicrocredits                     int64                    `json:"inputPriceMicrocredits"`
	OutputPriceMicrocredits                    int64                    `json:"outputPriceMicrocredits"`
	CachedPriceMicrocredits                    int64                    `json:"cachedPriceMicrocredits"`
	CacheWritePriceMicrocredits                int64                    `json:"cacheWritePriceMicrocredits"`
	ReferenceVideoBilling                      bool                     `json:"referenceVideoBilling"`
	ReferenceVideoUnitPriceMicrocredits        int64                    `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64                    `json:"referenceVideoOutputTokenPriceMicrocredits"`
	CapabilitySpec                             CapabilitySpec           `json:"capabilitySpec"`
	DefaultOptions                             map[string]any           `json:"defaultOptions"`
	Routes                                     []LogicalRouteRequest    `json:"routes"`
	// SourceChannelModelID 仅用于标识系统渠道模型同步投影来源；同步只补默认能力合同与线路，不覆盖已选价格策略与统一价字段。
	SourceChannelModelID string `json:"-"`
}

type LogicalRouteRequest struct {
	ChannelModelID string `json:"channelModelId"`
	Enabled        bool   `json:"enabled"`
	Priority       int    `json:"priority"`
	Weight         int    `json:"weight"`
}

type PublicLogicalModel struct {
	ImagePricing                               *pricevalue.ImagePricing      `json:"imagePricing,omitempty"`
	ID                                         string                        `json:"id"`
	Code                                       string                        `json:"code"`
	Name                                       string                        `json:"name"`
	Icon                                       string                        `json:"icon"`
	Description                                string                        `json:"description"`
	Capability                                 string                        `json:"capability"`
	SortOrder                                  int                           `json:"sortOrder"`
	PricePolicy                                string                        `json:"pricePolicy"`
	PricingMode                                string                        `json:"pricingMode"`
	DisplayPrice                               *int64                        `json:"displayPrice,omitempty"`
	PriceLabel                                 string                        `json:"priceLabel"`
	BillingMode                                string                        `json:"billingMode"`
	UnitPriceMicrocredits                      int64                         `json:"unitPriceMicrocredits"`
	InputPriceMicrocredits                     int64                         `json:"inputPriceMicrocredits"`
	OutputPriceMicrocredits                    int64                         `json:"outputPriceMicrocredits"`
	CachedPriceMicrocredits                    int64                         `json:"cachedPriceMicrocredits"`
	CacheWritePriceMicrocredits                int64                         `json:"cacheWritePriceMicrocredits"`
	ReferenceVideoBilling                      bool                          `json:"referenceVideoBilling"`
	ReferenceVideoUnitPriceMicrocredits        int64                         `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64                         `json:"referenceVideoOutputTokenPriceMicrocredits"`
	PriceTiers                                 []PublicLogicalModelPriceTier `json:"priceTiers"`
	CapabilitySpec                             CapabilitySpec                `json:"capabilitySpec"`
	// CapabilityProfiles 是创作端可见的匿名能力组合，不暴露其背后的供应线路关系。
	CapabilityProfiles []CapabilitySpec `json:"capabilityProfiles"`
	DefaultOptions     map[string]any   `json:"defaultOptions"`
	Available          bool             `json:"available"`
	// ThinkingLevels/ThinkingDefault/SupportsThinking 暴露文本模型可选思考深度（按路由能力合同聚合）。
	ThinkingLevels   []string `json:"thinkingLevels,omitempty"`
	ThinkingDefault  string   `json:"thinkingDefault,omitempty"`
	SupportsThinking bool     `json:"supportsThinking"`
	// VideoDraft 暴露视频逻辑模型当前可用供应线路聚合后的样片预览/成片能力（不暴露渠道/路由细节）。
	VideoDraft *VideoDraftCapability `json:"videoDraft,omitempty"`
	// Protocol 当逻辑模型主活跃路线为工作流协议时投影统一协议标识（如 "workflow"），不暴露底层供应渠道细节。
	Protocol string `json:"protocol,omitempty"`
	// Workflow 暴露工作流逻辑模型主活跃路线的脱敏工作流能力契约（仅含 kind 与启用字段，严禁携带 workflowJson）。
	Workflow *PublicWorkflowCapability `json:"workflow,omitempty"`
}

// PublicLogicalModelPriceTier 是创作端用于约束规格选择和展示当前报价的安全投影，
// 不暴露供应渠道、上游模型 ID 或内部路由信息。
type PublicLogicalModelPriceTier struct {
	ImagePricing                     *pricevalue.ImagePricing `json:"imagePricing,omitempty"`
	Selector                         map[string]string        `json:"selector"`
	VideoSeconds                     int                      `json:"videoSeconds"`
	BillingMode                      string                   `json:"billingMode"`
	PriceCurrency                    string                   `json:"priceCurrency"`
	UnitPriceMicrocredits            int64                    `json:"unitPriceMicrocredits"`
	UnitPriceCredits                 string                   `json:"priceCredits,omitempty"`
	InputTokenPriceMicrocredits      int64                    `json:"inputTokenPriceMicrocredits"`
	InputTokenPriceCredits           string                   `json:"inputPriceCredits,omitempty"`
	OutputTokenPriceMicrocredits     int64                    `json:"outputTokenPriceMicrocredits"`
	OutputTokenPriceCredits          string                   `json:"outputPriceCredits,omitempty"`
	CachedTokenPriceMicrocredits     int64                    `json:"cachedTokenPriceMicrocredits"`
	CachedTokenPriceCredits          string                   `json:"cachedPriceCredits,omitempty"`
	CacheWriteTokenPriceMicrocredits int64                    `json:"cacheWriteTokenPriceMicrocredits"`
	CacheWriteTokenPriceCredits      string                   `json:"cacheWritePriceCredits,omitempty"`
}

type AdminLogicalRoute struct {
	ID                    string `json:"id"`
	ChannelModelID        string `json:"channelModelId"`
	ChannelID             string `json:"channelId"`
	ChannelModelKey       string `json:"channelModelKey"`
	ChannelModelName      string `json:"channelModelName"`
	Enabled               bool   `json:"enabled"`
	Priority              int    `json:"priority"`
	Weight                int    `json:"weight"`
	Available             bool   `json:"available"`
	Broken                bool   `json:"broken,omitempty"`
	BrokenReason          string `json:"brokenReason,omitempty"`
	structurallyAvailable bool
	CapabilitySpec        CapabilitySpec `json:"capabilitySpec"`
}

type AdminLogicalModel struct {
	PublicLogicalModel
	Enabled            bool                `json:"enabled"`
	ActiveRevisionID   string              `json:"activeRevisionId"`
	RevisionVersion    int                 `json:"revisionVersion"`
	ConfigurationError string              `json:"configurationError,omitempty"`
	AvailabilityError  string              `json:"availabilityError,omitempty"`
	Routes             []AdminLogicalRoute `json:"routes"`
}

type RouteSimulationCandidate struct {
	RouteID          string   `json:"routeId"`
	ChannelModelID   string   `json:"channelModelId"`
	ChannelModelKey  string   `json:"channelModelKey"`
	ChannelModelName string   `json:"channelModelName"`
	Priority         int      `json:"priority"`
	Weight           int      `json:"weight"`
	Enabled          bool     `json:"enabled"`
	Matched          bool     `json:"matched"`
	Blocked          bool     `json:"blocked"`
	InPool           bool     `json:"inPool"`
	Reasons          []string `json:"reasons,omitempty"`
}

type RouteSimulationResult struct {
	ProductMatch CapabilityMatch            `json:"productMatch"`
	Candidates   []RouteSimulationCandidate `json:"candidates"`
}

// ChannelAllKeysExhausted 判断已配置密钥池的渠道是否所有 Key 均已停用或自动停用（免密渠道 len(Keys)==0 不算枯竭）。
func ChannelAllKeysExhausted(channel channelsdto.ModelChannel) bool {
	if len(channel.Keys) == 0 {
		return false
	}
	for _, key := range channel.Keys {
		if key.Status == channelsdto.ChannelKeyStatusActive {
			return false
		}
	}
	return true
}

// LogicalModelRouteChannelReady 统一判定单条供应线路在结构上是否可用（线路启用且权重>0、渠道模型启用、所属系统渠道启用且密钥池未枯竭）。
func LogicalModelRouteChannelReady(route channelsdto.LogicalModelRoute, channelModel channelsdto.ChannelModel, channel channelsdto.ModelChannel, channelExists bool) bool {
	return route.Enabled && route.Weight > 0 && channelModel.Enabled && channelExists && channel.Enabled && !ChannelAllKeysExhausted(channel)
}

// LogicalModelRouteBillingReady 统一判定渠道模型是否满足逻辑模型的计费策略与 Token 计费协议约束。
// 管理端诊断（BuildAdminLogicalModel）、保存校验与运行时路由目录（LoadRouteCatalog）共用此唯一实现，
// 避免后台诊断显示可用而运行时不可选。
func LogicalModelRouteBillingReady(item channelsdto.LogicalModel, channelModel channelsdto.ChannelModel) bool {
	if item.PricePolicy == "unified" && item.BillingMode == "token" && !SupportsTokenBilling(item.Capability, channelModel.Protocol) {
		return false
	}
	return ChannelModelSupportsPricePolicy(channelModel, item.PricePolicy)
}

func BuildAdminLogicalModel(item channelsdto.LogicalModel, graph *channelsrepository.LogicalModelGraph, systemChannelByID map[string]channelsdto.ModelChannel) (*AdminLogicalModel, error) {
	productSpec, err := DecodeCapabilitySpec(graph.Revision.CapabilitySpecJSON)
	if err != nil {
		return nil, err
	}
	channelModelByID := make(map[string]channelsdto.ChannelModel, len(graph.ChannelModels))
	for _, channelModel := range graph.ChannelModels {
		channelModelByID[channelModel.ID] = channelModel
	}
	admin := AdminLogicalModel{PublicLogicalModel: BuildPublicLogicalModel(CachedLogicalModel{Model: item, ProductSpec: productSpec, Defaults: map[string]any{}}, false), Enabled: item.Enabled, ActiveRevisionID: graph.Revision.ID, RevisionVersion: graph.Revision.Version, Routes: []AdminLogicalRoute{}}
	projectionRoutes := make([]CachedLogicalRoute, 0, len(graph.Routes))
	brokenRouteCount := 0
	for _, route := range graph.Routes {
		channelModel, channelOK := channelModelByID[route.ChannelModelID]
		if !channelOK {
			brokenRouteCount++
			admin.Routes = append(admin.Routes, AdminLogicalRoute{
				ID:             route.ID,
				ChannelModelID: route.ChannelModelID,
				Enabled:        route.Enabled,
				Priority:       route.Priority,
				Weight:         route.Weight,
				Available:      false,
				Broken:         true,
				BrokenReason:   "供应线路引用的渠道模型不存在或已删除",
			})
			continue
		}
		capabilitySpec, specErr := ChannelModelCapabilitySpecForPolicy(channelModel, item.PricePolicy)
		if specErr != nil {
			brokenRouteCount++
			admin.Routes = append(admin.Routes, AdminLogicalRoute{
				ID:               route.ID,
				ChannelModelID:   channelModel.ID,
				ChannelID:        channelModel.ChannelID,
				ChannelModelKey:  channelModel.ModelKey,
				ChannelModelName: channelModel.DisplayName,
				Enabled:          route.Enabled,
				Priority:         route.Priority,
				Weight:           route.Weight,
				Available:        false,
				Broken:           true,
				BrokenReason:     specErr.Error(),
			})
			continue
		}
		systemChannel, systemChannelOK := systemChannelByID[channelModel.ChannelID]
		structurallyAvailable := LogicalModelRouteChannelReady(route, channelModel, systemChannel, systemChannelOK)
		billingAvailable := LogicalModelRouteBillingReady(item, channelModel)
		available := structurallyAvailable && billingAvailable
		if structurallyAvailable {
			projectionRoutes = append(projectionRoutes, CachedLogicalRoute{
				Route:            route,
				CapabilitySpec:   capabilitySpec,
				ChannelModel:     channelModel,
				VideoDraft:       RouteVideoDraft(channelModel),
				WorkflowContract: ExtractRouteWorkflowContract(channelModel),
			})
		}
		admin.Routes = append(admin.Routes, AdminLogicalRoute{ID: route.ID, ChannelModelID: channelModel.ID, ChannelID: channelModel.ChannelID, ChannelModelKey: channelModel.ModelKey, ChannelModelName: channelModel.DisplayName, Enabled: route.Enabled, Priority: route.Priority, Weight: route.Weight, Available: available, structurallyAvailable: structurallyAvailable, CapabilitySpec: capabilitySpec})
	}
	routeSpecs := make([]CapabilitySpec, 0, len(admin.Routes))
	for _, route := range admin.Routes {
		if !route.Broken {
			routeSpecs = append(routeSpecs, route.CapabilitySpec)
		}
	}
	productSpec = CapabilitySpecWithRoutePresets(productSpec, routeSpecs)
	defaults, err := decodeLogicalDefaults(graph.Revision.DefaultOptionsJSON, productSpec)
	if err != nil {
		return nil, err
	}
	admin.PublicLogicalModel = BuildPublicLogicalModel(CachedLogicalModel{Model: item, ProductSpec: productSpec, Defaults: defaults, Routes: projectionRoutes}, false)
	// Admin and creator share the sanitized price projection of active routes.
	admin.CapabilitySpec = productSpec
	admin.DefaultOptions = defaults
	structuralRouteSpecs := structuralAdminRouteSpecs(admin.Routes)
	settlementRouteSpecs := settlementReadyAdminRouteSpecs(admin.Routes)
	admin.ConfigurationError = logicalModelConfigurationError(productSpec, structuralRouteSpecs)
	if admin.ConfigurationError == "" && brokenRouteCount > 0 && len(structuralRouteSpecs) == 0 {
		admin.ConfigurationError = "存在失效的供应线路，请清理或重新绑定渠道模型"
	}
	admin.AvailabilityError = LogicalModelAvailabilityError(item.PricePolicy, productSpec, structuralRouteSpecs, settlementRouteSpecs)
	admin.Available = len(settlementRouteSpecs) > 0 && admin.ConfigurationError == "" && admin.AvailabilityError == ""
	return &admin, nil
}

func countAvailableAdminRoutes(routes []AdminLogicalRoute) int {
	count := 0
	for _, route := range routes {
		if route.Available {
			count++
		}
	}
	return count
}

func structuralAdminRouteSpecs(routes []AdminLogicalRoute) []CapabilitySpec {
	result := make([]CapabilitySpec, 0, len(routes))
	for _, route := range routes {
		if route.structurallyAvailable {
			result = append(result, route.CapabilitySpec)
		}
	}
	return result
}

func settlementReadyAdminRouteSpecs(routes []AdminLogicalRoute) []CapabilitySpec {
	result := make([]CapabilitySpec, 0, countAvailableAdminRoutes(routes))
	for _, route := range routes {
		if route.Available {
			result = append(result, route.CapabilitySpec)
		}
	}
	return result
}

func AvailableCachedRouteSpecs(routes []CachedLogicalRoute) []CapabilitySpec {
	result := make([]CapabilitySpec, 0, len(routes))
	for _, route := range routes {
		if route.Route.Enabled && route.Route.Weight > 0 {
			result = append(result, route.CapabilitySpec)
		}
	}
	return result
}

func HasHealthyCachedRoute(routes []CachedLogicalRoute, isBlocked func(CachedLogicalRoute) bool) bool {
	for _, route := range routes {
		if route.Route.Enabled && route.Route.Weight > 0 && (isBlocked == nil || !isBlocked(route)) {
			return true
		}
	}
	return false
}

func LogicalModelCapabilityCovered(product CapabilitySpec, routeSpecs []CapabilitySpec) bool {
	return len(routeSpecs) > 0 && ValidateProductSpecWithinRoutes(product, routeSpecs) == nil
}

func logicalModelConfigurationError(product CapabilitySpec, routeSpecs []CapabilitySpec) string {
	if len(routeSpecs) == 0 || LogicalModelCapabilityCovered(product, routeSpecs) {
		return ""
	}
	return "供应线路已无法完整覆盖创作端能力，请调整线路或能力范围"
}

func LogicalModelAvailabilityError(pricePolicy string, product CapabilitySpec, structuralRouteSpecs, settlementRouteSpecs []CapabilitySpec) string {
	if len(structuralRouteSpecs) == 0 {
		return ""
	}
	switch pricePolicy {
	case "channel":
		if len(settlementRouteSpecs) == 0 {
			return "供应线路尚未配置可结算价格及必需成本，请先完善渠道模型价格与成本价"
		}
		if !LogicalModelCapabilityCovered(product, settlementRouteSpecs) {
			return "部分创作端能力只能由未配置价格或必需成本的渠道模型承接，请完善对应价格与成本"
		}
	case "unified":
		if len(settlementRouteSpecs) == 0 {
			return "供应线路尚未配置可结算成本，请先完善渠道模型成本价"
		}
		if !LogicalModelCapabilityCovered(product, settlementRouteSpecs) {
			return "部分创作端能力只能由未配置成本的渠道模型承接，请完善对应成本价"
		}
	}
	return ""
}

func LogicalModelNotFound(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }
