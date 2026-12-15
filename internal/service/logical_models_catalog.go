// 逻辑模型的前台目录与价格展示：把后台配置的逻辑模型投影成用户可见的列表和价格档。

package service

import (
	"encoding/json"
	"fmt"
	"sort"

	"mfncanvas/internal/imagebilling"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func PublicLogicalModelsForUser(actor model.AuthUser, intent *ModelRequestIntent) ([]PublicLogicalModel, error) {
	user, ok, err := repository.GetUserByID(actor.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, BadAuthRequest("用户不存在")
	}
	access, err := logicalGroupAccessForUser(user)
	if err != nil {
		return nil, err
	}
	return PublicLogicalModels(access, intent)
}

// PublicLogicalModels 只发布当前分组可用渠道上的线路；价格按分组换算为实际扣费的微积分。
func PublicLogicalModels(access *logicalGroupAccess, intent *ModelRequestIntent) ([]PublicLogicalModel, error) {
	if access == nil {
		return nil, BadAuthRequest("请先登录")
	}
	policy, err := repository.GetCreditPolicy()
	if err != nil {
		return nil, err
	}
	snapshot, err := getRouteCatalogSnapshot()
	if err != nil {
		return nil, err
	}
	result := make([]PublicLogicalModel, 0, len(snapshot.Ordered))
	for _, id := range snapshot.Ordered {
		cached, visible, groupErr := groupLogicalModel(policy, access, snapshot.Models[id])
		if groupErr != nil || !visible {
			continue
		}
		structuralSpecs := availableCachedRouteSpecs(cached.Routes)
		coverageValid := logicalModelCapabilityCovered(cached.ProductSpec, structuralSpecs)
		available := coverageValid && hasHealthyCachedRoute(cached.Routes)
		if intent != nil {
			resolvedIntent := *intent
			resolvedIntent.Options = mergeIntentDefaults(intent.Options, cached.Defaults)
			productMatch := MatchCapability(cached.ProductSpec, resolvedIntent)
			if !productMatch.Matched {
				continue
			}
			available = false
			if coverageValid {
				for _, route := range cached.Routes {
					priceCompatible := cached.Model.PricePolicy != "channel" || channelModelHasCompatiblePriceTier(route.ChannelModel, resolvedIntent, route.CapabilitySpec)
					if route.Route.Enabled && route.Route.Weight > 0 && !logicalRouteBlocked(route) && MatchCapability(route.CapabilitySpec, resolvedIntent).Matched && priceCompatible {
						available = true
						break
					}
				}
			}
		}
		result = append(result, publicLogicalModel(cached, available))
	}
	return result, nil
}

// groupLogicalModel 返回按分组过滤线路并换算价格后的副本，不修改共享路由快照。
// 没有任何可见线路时 visible=false；分组缺少货币兑换比例的线路被跳过。
func groupLogicalModel(policy model.CreditPolicy, access *logicalGroupAccess, cached cachedLogicalModel) (cachedLogicalModel, bool, error) {
	routes := make([]cachedLogicalRoute, 0, len(cached.Routes))
	for _, route := range cached.Routes {
		if !access.allowsChannel(route.ChannelModel.ChannelID) {
			continue
		}
		if cached.Model.PricePolicy == "channel" {
			channelModel := route.ChannelModel
			tiers := make([]model.ChannelModelPriceTier, len(channelModel.PriceTiers))
			copy(tiers, channelModel.PriceTiers)
			skip := false
			for index := range tiers {
				pricing, prices, err := groupTierPricesWithPolicy(policy, access, &channelModel, &tiers[index], channelModel.ModelKey)
				if err != nil {
					skip = true
					break
				}
				if tiers[index].ImagePricing != nil {
					converted, err := imagebilling.MapPrices(tiers[index].ImagePricing, func(price int64) (int64, error) {
						value, err := pricing.convertPrice(price)
						if err != nil {
							return 0, err
						}
						return effectiveCatalogPrice(value, pricing.MultiplierBPS), nil
					})
					if err != nil {
						return cached, false, err
					}
					tiers[index].ImagePricing = converted
				}
				tiers[index].UnitPriceMicrocredits = effectiveCatalogPrice(prices.Unit, pricing.MultiplierBPS)
				tiers[index].InputTokenPriceMicrocredits = effectiveCatalogPrice(prices.Input, pricing.MultiplierBPS)
				tiers[index].OutputTokenPriceMicrocredits = effectiveCatalogPrice(prices.Output, pricing.MultiplierBPS)
				tiers[index].CachedTokenPriceMicrocredits = effectiveCatalogPrice(prices.Cached, pricing.MultiplierBPS)
				tiers[index].CacheWriteTokenPriceMicrocredits = effectiveCatalogPrice(prices.CacheWrite, pricing.MultiplierBPS)
			}
			if skip {
				continue
			}
			channelModel.PriceTiers = tiers
			route.ChannelModel = channelModel
		}
		routes = append(routes, route)
	}
	if len(routes) == 0 && len(cached.Routes) > 0 {
		return cached, false, nil
	}
	cached.Routes = routes
	if cached.Model.PricePolicy != "channel" {
		pricing, err := access.pricing(model.PriceCurrencyCredits, cached.Model.Code)
		if err != nil {
			return cached, false, err
		}
		item := cached.Model
		if item.ImagePricing != nil {
			converted, err := imagebilling.MapPrices(item.ImagePricing, func(price int64) (int64, error) { return effectiveCatalogPrice(price, pricing.MultiplierBPS), nil })
			if err != nil {
				return cached, false, err
			}
			item.ImagePricing = converted
		}
		item.UnitPriceMicrocredits = effectiveCatalogPrice(item.UnitPriceMicrocredits, pricing.MultiplierBPS)
		item.InputPriceMicrocredits = effectiveCatalogPrice(item.InputPriceMicrocredits, pricing.MultiplierBPS)
		item.OutputPriceMicrocredits = effectiveCatalogPrice(item.OutputPriceMicrocredits, pricing.MultiplierBPS)
		item.CachedPriceMicrocredits = effectiveCatalogPrice(item.CachedPriceMicrocredits, pricing.MultiplierBPS)
		item.CacheWritePriceMicrocredits = effectiveCatalogPrice(item.CacheWritePriceMicrocredits, pricing.MultiplierBPS)
		cached.Model = item
	}
	return cached, true, nil
}

func publicLogicalModel(cached cachedLogicalModel, available bool) PublicLogicalModel {
	item := cached.Model
	productSpec := capabilitySpecWithRoutePresets(cached.ProductSpec, enabledLogicalRouteSpecs(cached.Routes))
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

	return PublicLogicalModel{
		ImagePricing: item.ImagePricing,
		ID:           item.ID, Code: item.Code, Name: item.Name, Icon: item.Icon,
		Description: item.Description, Capability: item.Capability, SortOrder: item.SortOrder,
		PricePolicy: item.PricePolicy, PricingMode: pricingMode, DisplayPrice: displayPrice,
		PriceLabel: priceLabel, BillingMode: item.BillingMode,
		UnitPriceMicrocredits:       item.UnitPriceMicrocredits,
		InputPriceMicrocredits:      item.InputPriceMicrocredits,
		OutputPriceMicrocredits:     item.OutputPriceMicrocredits,
		CachedPriceMicrocredits:     item.CachedPriceMicrocredits,
		CacheWritePriceMicrocredits: item.CacheWritePriceMicrocredits,
		PriceTiers:                  priceTiers,
		CapabilitySpec:              productSpec, CapabilityProfiles: profiles,
		DefaultOptions: cached.Defaults, Available: available,
	}
}

func publicLogicalModelPriceTiers(cached cachedLogicalModel) []PublicLogicalModelPriceTier {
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
				selector = model.ChannelModelPriceTierSelector(tier)
				if validateImageParameterPriceSelector(parameters, selector) != nil {
					continue
				}
			}
			_, selectorKey, selectorErr := model.CanonicalSKUSelector(selector)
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

func enabledLogicalRouteSpecs(routes []cachedLogicalRoute) []CapabilitySpec {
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
		sort.SliceStable(values, func(i, j int) bool { return normalizedScalar(values[i]) < normalizedScalar(values[j]) })
		constraint.Values = values
		copySpec.Options[name] = constraint
	}
	encoded, _ := json.Marshal(copySpec)
	return string(encoded)
}
