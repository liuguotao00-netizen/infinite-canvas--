// 逻辑模型的前台目录与价格展示：把后台配置的逻辑模型投影成用户可见的列表和价格档。

package service

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/shared/billingrules"
	pricevalue "mfncanvas/internal/shared/pricing"
)

func BuildPublicLogicalModel(cached CachedLogicalModel, available bool) PublicLogicalModel {
	item := cached.Model
	productSpec := CapabilitySpecWithRoutePresets(cached.ProductSpec, enabledLogicalRouteSpecs(cached.Routes))
	profiles := make([]CapabilitySpec, 0, len(cached.Routes))
	seen := make(map[string]bool, len(cached.Routes))
	for _, route := range cached.Routes {
		if !route.Route.Enabled || route.Route.Weight <= 0 {
			continue
		}
		key := capabilityFingerprint(route.CapabilitySpec)
		if !seen[key] {
			seen[key] = true
			profiles = append(profiles, route.CapabilitySpec)
		}
	}

	priceTiers := publicLogicalModelPriceTiers(cached)
	pricingMode, displayPrice, priceLabel := computeModelPriceDisplay(item, priceTiers)
	thinkingLevels, thinkingDefault, supportsThinking := publicLogicalThinking(cached)
	videoDraft := PublicLogicalVideoDraft(cached, nil)
	workflowContract := PublicLogicalWorkflowContract(cached, nil)
	publicProtocol := ""
	var publicWorkflow *PublicWorkflowCapability
	if workflowContract != nil {
		publicProtocol = workflowContract.Protocol
		publicWorkflow = workflowContract.Workflow
	}

	return PublicLogicalModel{
		ImagePricing: item.ImagePricing,
		ID:           item.ID, Code: item.Code, Name: item.Name, Icon: item.Icon,
		Description: item.Description, Capability: item.Capability, SortOrder: item.SortOrder,
		PricePolicy: item.PricePolicy, PricingMode: pricingMode, DisplayPrice: displayPrice,
		PriceLabel: priceLabel, BillingMode: item.BillingMode,
		UnitPriceMicrocredits:                      item.UnitPriceMicrocredits,
		InputPriceMicrocredits:                     item.InputPriceMicrocredits,
		OutputPriceMicrocredits:                    item.OutputPriceMicrocredits,
		CachedPriceMicrocredits:                    item.CachedPriceMicrocredits,
		CacheWritePriceMicrocredits:                item.CacheWritePriceMicrocredits,
		ReferenceVideoBilling:                      item.ReferenceVideoBilling,
		ReferenceVideoUnitPriceMicrocredits:        item.ReferenceVideoUnitPriceMicrocredits,
		ReferenceVideoOutputTokenPriceMicrocredits: item.ReferenceVideoOutputTokenPriceMicrocredits,
		PriceTiers:     priceTiers,
		CapabilitySpec: productSpec, CapabilityProfiles: profiles,
		DefaultOptions: cached.Defaults, Available: available,
		ThinkingLevels: thinkingLevels, ThinkingDefault: thinkingDefault, SupportsThinking: supportsThinking,
		VideoDraft: videoDraft,
		Protocol:   publicProtocol,
		Workflow:   publicWorkflow,
	}
}

// RouteWorkflowContract 保存单条供应线路的工作流脱敏契约（与 RouteVideoDraft 同构）。
type RouteWorkflowContract struct {
	Protocol string
	Workflow *PublicWorkflowCapability
}

// ExtractRouteWorkflowContract 从工作流协议渠道模型的存库能力合同中提取脱敏工作流契约（零 workflowJson / workflowGraph）。
func ExtractRouteWorkflowContract(channelModel channelsdto.ChannelModel) *RouteWorkflowContract {
	if !channelsdto.IsWorkflowProviderProtocol(channelModel.Protocol) {
		return nil
	}
	raw := strings.TrimSpace(channelModel.CapabilityConfigJSON)
	if raw == "" {
		return nil
	}
	profile, err := DecodeModelCapabilityConfig([]byte(raw))
	if err != nil || profile == nil || profile.Workflow == nil {
		return nil
	}
	kind := strings.ToLower(strings.TrimSpace(profile.Workflow.Kind))
	if kind != "workflow" && kind != "app" {
		return nil
	}
	sanitized := SanitizePublicWorkflowCapability(profile.Workflow)
	if sanitized == nil {
		return nil
	}
	sanitized.Kind = kind
	return &RouteWorkflowContract{
		Protocol: "workflow",
		Workflow: sanitized,
	}
}

// cloneRouteWorkflowContract 深拷贝工作流脱敏契约，防止前台目录返回共享底层切片。
func cloneRouteWorkflowContract(src *RouteWorkflowContract) *RouteWorkflowContract {
	if src == nil || src.Workflow == nil {
		return nil
	}
	return &RouteWorkflowContract{
		Protocol: src.Protocol,
		Workflow: &PublicWorkflowCapability{
			Kind:   src.Workflow.Kind,
			Fields: cloneEnabledWorkflowFields(src.Workflow.Fields),
		},
	}
}

// PublicLogicalWorkflowContract 按启用且权重 > 0 的主活跃路线（优先高 Priority、同级高 Weight）提取脱敏工作流协议与字段契约。
func PublicLogicalWorkflowContract(cached CachedLogicalModel, isBlocked func(CachedLogicalRoute) bool) *RouteWorkflowContract {
	type candidate struct {
		priority int
		weight   int
		contract *RouteWorkflowContract
	}
	candidates := make([]candidate, 0, len(cached.Routes))
	for _, route := range cached.Routes {
		if !route.Route.Enabled || route.Route.Weight <= 0 {
			continue
		}
		if isBlocked != nil && isBlocked(route) {
			continue
		}
		contract := route.WorkflowContract
		if contract == nil {
			contract = ExtractRouteWorkflowContract(route.ChannelModel)
		}
		if contract == nil || contract.Workflow == nil {
			continue
		}
		candidates = append(candidates, candidate{
			priority: route.Route.Priority,
			weight:   route.Route.Weight,
			contract: contract,
		})
	}
	if len(candidates) == 0 {
		return nil
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].priority != candidates[j].priority {
			return candidates[i].priority > candidates[j].priority
		}
		return candidates[i].weight > candidates[j].weight
	})
	return cloneRouteWorkflowContract(candidates[0].contract)
}

// RouteVideoDraft 从渠道模型存库能力合同中提取有效的视频样片能力（深拷贝）。
func RouteVideoDraft(channelModel channelsdto.ChannelModel) *VideoDraftCapability {
	if NormalizeCapability(channelModel.Capability) != "video" {
		return nil
	}
	raw := strings.TrimSpace(channelModel.CapabilityConfigJSON)
	if raw == "" {
		return nil
	}
	profile, err := DecodeModelCapabilityConfig([]byte(raw))
	if err != nil || profile == nil || profile.Video == nil || profile.Video.Draft == nil {
		return nil
	}
	draft := profile.Video.Draft
	resolution := strings.TrimSpace(draft.Resolution)
	if resolution == "" || len(draft.FinalResolutions) == 0 {
		return nil
	}
	finals := make([]string, 0, len(draft.FinalResolutions))
	for _, item := range draft.FinalResolutions {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" && !containsCapabilityString(finals, trimmed) {
			finals = append(finals, trimmed)
		}
	}
	if len(finals) == 0 {
		return nil
	}
	return &VideoDraftCapability{
		Resolution:       resolution,
		FinalResolutions: finals,
		ReferenceOnly:    draft.ReferenceOnly,
	}
}

// CachedRouteVideoDraft 返回路由缓存或即时解码的视频样片能力，并按逻辑模型产品规格裁剪允许的分辨率。
func CachedRouteVideoDraft(route CachedLogicalRoute, productSpec CapabilitySpec) *VideoDraftCapability {
	draft := route.VideoDraft
	if draft == nil {
		draft = RouteVideoDraft(route.ChannelModel)
	}
	if draft == nil {
		return nil
	}
	resolution := strings.TrimSpace(draft.Resolution)
	if resolution == "" {
		return nil
	}
	vqConstraint, hasVQConstraint := productSpec.Options["vquality"]
	if hasVQConstraint && !MatchOptionConstraint("vquality", vqConstraint, resolution) {
		return nil
	}
	finals := make([]string, 0, len(draft.FinalResolutions))
	for _, item := range draft.FinalResolutions {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if hasVQConstraint && !MatchOptionConstraint("vquality", vqConstraint, trimmed) {
			continue
		}
		if !containsCapabilityString(finals, trimmed) {
			finals = append(finals, trimmed)
		}
	}
	if len(finals) == 0 {
		return nil
	}
	return &VideoDraftCapability{
		Resolution:       resolution,
		FinalResolutions: finals,
		ReferenceOnly:    draft.ReferenceOnly,
	}
}

// PublicLogicalVideoDraft 从健康且支持视频样片的启用供应线路聚合对外样片能力；
// 仅当至少存在一条未熔断的支持线路时返回非空配置，并对同预览分辨率的支持线路求成片分辨率与 referenceOnly 交集。
func PublicLogicalVideoDraft(cached CachedLogicalModel, isBlocked func(CachedLogicalRoute) bool) *VideoDraftCapability {
	if NormalizeCapability(cached.Model.Capability) != "video" {
		return nil
	}
	type candidate struct {
		priority int
		draft    *VideoDraftCapability
	}
	candidates := make([]candidate, 0, len(cached.Routes))
	for _, route := range cached.Routes {
		if !route.Route.Enabled || route.Route.Weight <= 0 {
			continue
		}
		if isBlocked != nil && isBlocked(route) {
			continue
		}
		draft := CachedRouteVideoDraft(route, cached.ProductSpec)
		if draft == nil {
			continue
		}
		candidates = append(candidates, candidate{priority: route.Route.Priority, draft: draft})
	}
	if len(candidates) == 0 {
		return nil
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].priority > candidates[j].priority
	})
	primary := candidates[0].draft
	primaryResKey := strings.ToLower(billingrules.CanonicalVideoResolution(primary.Resolution))
	matching := make([]*VideoDraftCapability, 0, len(candidates))
	for _, item := range candidates {
		if strings.ToLower(billingrules.CanonicalVideoResolution(item.draft.Resolution)) == primaryResKey {
			matching = append(matching, item.draft)
		}
	}
	finals := append([]string(nil), primary.FinalResolutions...)
	refOnly := primary.ReferenceOnly
	for _, other := range matching[1:] {
		refOnly = refOnly && other.ReferenceOnly
		next := make([]string, 0, len(finals))
		for _, res := range finals {
			if MatchVideoResolution(&VideoCapabilityConfig{Resolutions: other.FinalResolutions}, res) != "" {
				next = append(next, res)
			}
		}
		finals = next
	}
	if len(finals) == 0 {
		// 多路由成片交集为空时退回最高优先级支持线路的有效配置，保证暴露能力可真实执行。
		finals = append([]string(nil), primary.FinalResolutions...)
		refOnly = primary.ReferenceOnly
	}
	return &VideoDraftCapability{
		Resolution:       primary.Resolution,
		FinalResolutions: finals,
		ReferenceOnly:    refOnly,
	}
}

// publicLogicalThinking 从全部启用的供应线路按交集聚合文本思考深度能力；不暴露渠道/路由细节。
// 任意启用线路不支持思考视为仅支持 off，只有所有启用线路共同支持的档位才会暴露给前端，
// 保证用户选择的思考深度在多路由切换或负载均衡时真实可用。
func publicLogicalThinking(cached CachedLogicalModel) ([]string, string, bool) {
	if NormalizeCapability(cached.Model.Capability) != "text" {
		return nil, "", false
	}
	enabledRoutes := make([]CachedLogicalRoute, 0, len(cached.Routes))
	for _, route := range cached.Routes {
		if route.Route.Enabled && route.Route.Weight > 0 {
			enabledRoutes = append(enabledRoutes, route)
		}
	}
	if len(enabledRoutes) == 0 {
		return []string{ThinkingLevelOff}, ThinkingLevelOff, false
	}
	// 按优先级降序稳定排序，使多路由默认档位选择确定且与入参切片顺序无关。
	sort.SliceStable(enabledRoutes, func(i, j int) bool {
		return enabledRoutes[i].Route.Priority > enabledRoutes[j].Route.Priority
	})
	var intersection map[string]bool
	routeDefaults := make([]string, 0, len(enabledRoutes))
	for _, route := range enabledRoutes {
		levels, defaultLevel := routeThinkingSupport(route)
		routeDefaults = append(routeDefaults, defaultLevel)
		if intersection == nil {
			intersection = make(map[string]bool, len(levels))
			for level := range levels {
				intersection[level] = true
			}
			continue
		}
		for level := range intersection {
			if !levels[level] {
				delete(intersection, level)
			}
		}
	}
	if len(intersection) == 0 {
		return []string{ThinkingLevelOff}, ThinkingLevelOff, false
	}
	// 若逻辑模型显式裁剪了 thinkingLevel 能力范围，则进一步按裁剪范围求交集。
	if scoped, ok := cached.ProductSpec.Options["thinkingLevel"]; ok && len(scoped.Values) > 0 {
		allowed := make(map[string]bool, len(scoped.Values))
		for _, raw := range scoped.Values {
			level := strings.ToLower(strings.TrimSpace(NormalizedScalar(raw)))
			if level != "" {
				allowed[level] = true
			}
		}
		if len(allowed) > 0 {
			for level := range intersection {
				if !allowed[level] {
					delete(intersection, level)
				}
			}
			if len(intersection) == 0 {
				return []string{ThinkingLevelOff}, ThinkingLevelOff, false
			}
		}
	}
	ordered := make([]string, 0, len(intersection))
	used := make(map[string]bool, len(intersection))
	for _, level := range thinkingLevelOrder() {
		if intersection[level] {
			ordered = append(ordered, level)
			used[level] = true
		}
	}
	extras := make([]string, 0)
	for level := range intersection {
		if !used[level] {
			extras = append(extras, level)
		}
	}
	sort.Strings(extras)
	ordered = append(ordered, extras...)

	hasNonOff := false
	for _, level := range ordered {
		if level != ThinkingLevelOff {
			hasNonOff = true
			break
		}
	}
	if !hasNonOff {
		return []string{ThinkingLevelOff}, ThinkingLevelOff, false
	}
	defaultLevel := ""
	for _, candidate := range routeDefaults {
		if candidate != "" && intersection[candidate] {
			defaultLevel = candidate
			break
		}
	}
	if defaultLevel == "" {
		if intersection[ThinkingLevelOff] {
			defaultLevel = ThinkingLevelOff
		} else {
			defaultLevel = ordered[0]
		}
	}
	return ordered, defaultLevel, true
}

// routeThinkingSupport 提取单条供应线路支持的思考档位集合与默认档位；未声明思考视为仅支持 off。
func routeThinkingSupport(route CachedLogicalRoute) (map[string]bool, string) {
	raw := strings.TrimSpace(route.ChannelModel.CapabilityConfigJSON)
	if raw == "" {
		return map[string]bool{ThinkingLevelOff: true}, ThinkingLevelOff
	}
	profile, err := DecodeModelCapabilityConfig([]byte(raw))
	if err != nil || profile == nil || profile.Text == nil || profile.Text.Thinking == nil {
		return map[string]bool{ThinkingLevelOff: true}, ThinkingLevelOff
	}
	thinking := profile.Text.Thinking
	if strings.EqualFold(strings.TrimSpace(thinking.Mode), ThinkingModeNone) || len(thinking.Levels) == 0 {
		return map[string]bool{ThinkingLevelOff: true}, ThinkingLevelOff
	}
	levels := make(map[string]bool, len(thinking.Levels))
	for _, level := range thinking.Levels {
		normalized := strings.ToLower(strings.TrimSpace(level))
		if normalized != "" {
			levels[normalized] = true
		}
	}
	if len(levels) == 0 {
		return map[string]bool{ThinkingLevelOff: true}, ThinkingLevelOff
	}
	defaultLevel := strings.ToLower(strings.TrimSpace(thinking.Default))
	if defaultLevel == "" || !levels[defaultLevel] {
		defaultLevel = ""
	}
	return levels, defaultLevel
}

func publicLogicalModelPriceTiers(cached CachedLogicalModel) []PublicLogicalModelPriceTier {
	if cached.Model.PricePolicy != "channel" {
		return []PublicLogicalModelPriceTier{}
	}
	result := make([]PublicLogicalModelPriceTier, 0)
	seen := make(map[string]bool)
	for _, route := range cached.Routes {
		if !route.Route.Enabled || route.Route.Weight <= 0 {
			continue
		}
		for _, tier := range route.ChannelModel.PriceTiers {
			if !tier.Enabled || !tier.PriceConfigured {
				continue
			}
			selector := skuSelectorForTier(&tier)
			if parameters := route.CapabilitySpec.ImageParameters; parameters != nil {
				selector = channelsdto.ChannelModelPriceTierSelector(tier)
				if ValidateImageParameterPriceSelector(parameters, selector) != nil {
					continue
				}
			}
			_, selectorKey, selectorErr := pricevalue.CanonicalSKUSelector(selector)
			if selectorErr != nil {
				continue
			}
			key := fmt.Sprintf("%s:%s:%d:%d:%d:%d:%d", selectorKey, tier.BillingMode, tier.UnitPriceMicrocredits, tier.InputTokenPriceMicrocredits, tier.OutputTokenPriceMicrocredits, tier.CachedTokenPriceMicrocredits, tier.CacheWriteTokenPriceMicrocredits)
			if tier.ImagePricing != nil {
				raw, err := json.Marshal(tier.ImagePricing)
				if err != nil {
					continue
				}
				key += ":" + string(raw)
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			result = append(result, PublicLogicalModelPriceTier{ImagePricing: tier.ImagePricing, Selector: selector, VideoSeconds: tierSelectorVideoSeconds(tier), BillingMode: tier.BillingMode, PriceCurrency: route.ChannelModel.PriceCurrency, UnitPriceMicrocredits: tier.UnitPriceMicrocredits, InputTokenPriceMicrocredits: tier.InputTokenPriceMicrocredits, OutputTokenPriceMicrocredits: tier.OutputTokenPriceMicrocredits, CachedTokenPriceMicrocredits: tier.CachedTokenPriceMicrocredits, CacheWriteTokenPriceMicrocredits: tier.CacheWriteTokenPriceMicrocredits})
		}
	}
	return result
}

func enabledLogicalRouteSpecs(routes []CachedLogicalRoute) []CapabilitySpec {
	specs := make([]CapabilitySpec, 0, len(routes))
	for _, route := range routes {
		if !route.Route.Enabled || route.Route.Weight <= 0 {
			continue
		}
		specs = append(specs, route.CapabilitySpec)
	}
	return specs
}

// capabilityFingerprint 用规范化后的结构去重能力画像；不能直接依赖原始 JSON，
// 因为同一组枚举能力的数组顺序不应造成重复展示。
func capabilityFingerprint(spec CapabilitySpec) string {
	copySpec := spec
	copySpec.Operations = append([]string(nil), spec.Operations...)
	sort.Strings(copySpec.Operations)
	copySpec.Inputs = make(map[string]InputConstraint, len(spec.Inputs))
	for name, constraint := range spec.Inputs {
		copySpec.Inputs[name] = constraint
	}
	copySpec.Options = make(map[string]OptionConstraint, len(spec.Options))
	for name, constraint := range spec.Options {
		values := append([]any(nil), constraint.Values...)
		sort.SliceStable(values, func(i, j int) bool { return NormalizedScalar(values[i]) < NormalizedScalar(values[j]) })
		constraint.Values = values
		copySpec.Options[name] = constraint
	}
	encoded, _ := json.Marshal(copySpec)
	return string(encoded)
}
