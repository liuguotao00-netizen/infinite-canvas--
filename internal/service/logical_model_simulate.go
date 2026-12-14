package service

import (
	"sort"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// RouteSimulationCandidate 管理端选路模拟的一条供应线路。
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

// RouteProductMatch 前台模型能力是否接得住这次模拟请求。
type RouteProductMatch struct {
	Matched bool     `json:"matched"`
	Reasons []string `json:"reasons,omitempty"`
}

// RouteSimulationResult 模拟结果：产品匹配 + 按优先级排列的候选线路。
type RouteSimulationResult struct {
	ProductMatch RouteProductMatch          `json:"productMatch"`
	Candidates   []RouteSimulationCandidate `json:"candidates"`
}

// SimulateLogicalModelRoute 按当前供应图解释一次请求会落到哪些线路。不真正发上游、不扣积分。
func SimulateLogicalModelRoute(actor model.AuthUser, logicalModelID string, intent ModelRequestIntent) (*RouteSimulationResult, error) {
	if actor.Role != model.UserRoleAdmin {
		return nil, ForbiddenError("需要管理员权限")
	}
	logicalModelID = strings.TrimSpace(logicalModelID)
	if logicalModelID == "" {
		return nil, BadAuthRequest("模型 ID 无效")
	}
	graph, err := repository.LoadLogicalModelGraphByID(logicalModelID)
	if err != nil {
		return nil, err
	}
	if graph == nil || strings.TrimSpace(graph.Model.ID) == "" {
		return nil, BadAuthRequest("模型不存在")
	}
	for id, cm := range graph.ChannelModels {
		if err := repository.AttachChannelModelPriceTiers(&cm); err != nil {
			return nil, err
		}
		graph.ChannelModels[id] = cm
	}
	channels, err := loadSimulationChannels(graph)
	if err != nil {
		return nil, err
	}
	capability := strings.ToLower(strings.TrimSpace(intent.Capability))
	if capability == "" {
		capability = strings.ToLower(strings.TrimSpace(graph.Model.Capability))
	}
	return &RouteSimulationResult{
		ProductMatch: matchLogicalProduct(graph.Model, capability),
		Candidates:   diagnoseLogicalRoutes(graph, channels, capability, intent),
	}, nil
}

func loadSimulationChannels(graph *model.LogicalModelGraph) (map[string]model.ModelChannel, error) {
	channels := map[string]model.ModelChannel{}
	if graph == nil {
		return channels, nil
	}
	for _, cm := range graph.ChannelModels {
		id := strings.TrimSpace(cm.ChannelID)
		if id == "" {
			continue
		}
		if _, ok := channels[id]; ok {
			continue
		}
		channel, found, err := repository.GetModelChannel(id)
		if err != nil {
			return nil, err
		}
		if found {
			channels[id] = channel
		}
	}
	return channels, nil
}

func matchLogicalProduct(item model.LogicalModel, capability string) RouteProductMatch {
	reasons := make([]string, 0, 2)
	capability = strings.ToLower(strings.TrimSpace(capability))
	modelCapability := strings.ToLower(strings.TrimSpace(item.Capability))
	if !item.Enabled {
		reasons = append(reasons, "前台模型已停用，结果仅供预览")
	}
	if strings.TrimSpace(item.ActiveRevisionID) == "" {
		reasons = append(reasons, "尚未发布供应线路")
	}
	switch capability {
	case "text", "image", "video", "audio", "workflow":
	default:
		reasons = append(reasons, "能力类型无效")
		return RouteProductMatch{Matched: false, Reasons: reasons}
	}
	if modelCapability != "" && modelCapability != "workflow" && modelCapability != capability {
		reasons = append(reasons, "模型能力与请求不匹配")
		return RouteProductMatch{Matched: false, Reasons: reasons}
	}
	return RouteProductMatch{Matched: true, Reasons: reasons}
}

func diagnoseLogicalRoutes(graph *model.LogicalModelGraph, channels map[string]model.ModelChannel, capability string, intent ModelRequestIntent) []RouteSimulationCandidate {
	if graph == nil || len(graph.Routes) == 0 {
		return []RouteSimulationCandidate{}
	}
	result := make([]RouteSimulationCandidate, 0, len(graph.Routes))
	poolPriority := 0
	hasPool := false
	for _, route := range graph.Routes {
		candidate := RouteSimulationCandidate{
			RouteID:        route.ID,
			ChannelModelID: route.ChannelModelID,
			Priority:       route.Priority,
			Weight:         route.Weight,
			Enabled:        route.Enabled,
		}
		reasons := make([]string, 0, 3)
		blocked := false
		if !route.Enabled {
			blocked = true
			reasons = append(reasons, "线路已停用")
		}
		if route.Weight <= 0 {
			blocked = true
			reasons = append(reasons, "权重必须大于 0")
		}
		cm, ok := graph.ChannelModels[route.ChannelModelID]
		matched := false
		if !ok {
			blocked = true
			reasons = append(reasons, "渠道模型不存在")
		} else {
			candidate.ChannelModelKey = cm.ModelKey
			candidate.ChannelModelName = adminFirstNonEmpty(cm.DisplayName, cm.ModelKey)
			if !cm.Enabled {
				blocked = true
				reasons = append(reasons, "渠道模型已停用")
			}
			channel, found := channels[strings.TrimSpace(cm.ChannelID)]
			if strings.TrimSpace(cm.ChannelID) == "" || !found {
				blocked = true
				reasons = append(reasons, "渠道不存在")
			} else if !channel.Enabled {
				blocked = true
				reasons = append(reasons, "渠道已停用")
			}
			fit, fitReasons := routeSelectionFit(cm, graph.Model.PricePolicy, capability, intent)
			matched = fit
			reasons = append(reasons, fitReasons...)
		}
		candidate.Matched = matched
		candidate.Blocked = blocked
		if len(reasons) > 0 {
			candidate.Reasons = reasons
		}
		if route.Enabled && route.Weight > 0 && matched && !blocked && (!hasPool || route.Priority > poolPriority) {
			poolPriority = route.Priority
			hasPool = true
		}
		result = append(result, candidate)
	}
	for i := range result {
		result[i].InPool = hasPool && result[i].Enabled && result[i].Weight > 0 && result[i].Matched && !result[i].Blocked && result[i].Priority == poolPriority
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Priority != result[j].Priority {
			return result[i].Priority > result[j].Priority
		}
		return result[i].Weight > result[j].Weight
	})
	return result
}

func routeSelectionFit(cm model.ChannelModel, pricePolicy, capability string, intent ModelRequestIntent) (bool, []string) {
	if !routeMatchesCapability(cm.Capability, capability) {
		return false, []string{"能力不匹配"}
	}
	reasons := make([]string, 0, 2)
	if model.NormalizePricePolicy(pricePolicy) != model.PricePolicyUnified {
		if !channelModelHasConfiguredTier(cm) {
			reasons = append(reasons, "没有可结算价格档")
		}
		if mismatch := optionTierMismatch(cm, capability, intent); mismatch != "" {
			return false, append(reasons, mismatch)
		}
	}
	return true, reasons
}

func channelModelHasConfiguredTier(cm model.ChannelModel) bool {
	for _, tier := range cm.PriceTiers {
		if tier.Enabled && tier.PriceConfigured {
			return true
		}
	}
	return false
}

func optionTierMismatch(cm model.ChannelModel, capability string, intent ModelRequestIntent) string {
	input := map[string]any{}
	for key, value := range intent.Options {
		input[key] = value
	}
	if operation := strings.TrimSpace(intent.Operation); operation != "" {
		if _, exists := input["operation"]; !exists {
			input["operation"] = operation
		}
	}
	if len(input) == 0 {
		return ""
	}
	ctx := BuildBillingQuoteContext(capability, input)
	if len(ctx) == 0 {
		return ""
	}
	resolution := billingResolutionLabel(capability, ctx)
	sawConstraint := false
	for _, tier := range cm.PriceTiers {
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		selector, _ := decodePriceTierSelector(tier.SelectorJSON)
		if len(selector) == 0 {
			return ""
		}
		relevant := false
		for key := range selector {
			if requestHasSelector(key, resolution, ctx) {
				relevant = true
				break
			}
		}
		if !relevant {
			continue
		}
		sawConstraint = true
		if ok, _ := matchPriceTierSelector(selector, resolution, ctx); ok {
			return ""
		}
	}
	if !sawConstraint {
		return ""
	}
	return "当前参数没有可结算价格档"
}

func requestHasSelector(key, resolution string, ctx map[string]string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "resolution":
		return strings.TrimSpace(resolution) != "" || strings.TrimSpace(ctx["resolution"]) != ""
	default:
		return strings.TrimSpace(ctx[key]) != ""
	}
}
