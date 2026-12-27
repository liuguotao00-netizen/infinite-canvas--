// 逻辑模型的前台目录与价格展示：把后台配置的逻辑模型投影成用户可见的列表和价格档。

package service

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"

	"encoding/json"
	"fmt"
	pricevalue "mfncanvas/internal/shared/pricing"

	"sort"
	"strings"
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
