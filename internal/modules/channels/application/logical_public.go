package application

import (
	"context"
	"math"
	"strings"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/billingrules"
)

func (svc Service) isLogicalRouteBlocked(route channelssvc.CachedLogicalRoute) bool {
	if svc.breaker == nil {
		return false
	}
	return svc.breaker.IsRouteBlocked(context.Background(), route)
}

func (svc Service) getRouteCatalogSnapshot() (*channelssvc.RouteSnapshot, error) {
	if svc.useDirectStore {
		return channelssvc.LoadRouteCatalog(svc.store)
	}
	return svc.catalog.Get(func() (*channelssvc.RouteSnapshot, error) { return channelssvc.LoadRouteCatalog(svc.store) })
}

// PublicLogicalModelsForUser 返回当前用户分组可见的前台模型目录。
func (svc Service) PublicLogicalModelsForUser(actor Actor, intent *channelssvc.ModelRequestIntent) ([]channelssvc.PublicLogicalModel, error) {
	access, err := svc.userGroupAccess(actor.ID)
	if err != nil {
		return nil, kernel.BadRequest("用户不存在")
	}
	return svc.PublicLogicalModels(access, intent)
}

// PublicLogicalModels 只发布当前分组可用渠道上的线路；价格按分组换算为实际扣费的微积分。
func (svc Service) PublicLogicalModels(access UserGroupAccess, intent *channelssvc.ModelRequestIntent) ([]channelssvc.PublicLogicalModel, error) {
	if access.UserID == "" && access.GroupCode == "" {
		return nil, kernel.BadRequest("请先登录")
	}
	snapshot, err := svc.getRouteCatalogSnapshot()
	if err != nil {
		return nil, err
	}
	result := make([]channelssvc.PublicLogicalModel, 0, len(snapshot.Ordered))
	for _, id := range snapshot.Ordered {
		cached, visible := svc.groupLogicalModel(access, snapshot.Models[id])
		if !visible {
			continue
		}
		structuralSpecs := channelssvc.AvailableCachedRouteSpecs(cached.Routes)
		coverageValid := channelssvc.LogicalModelCapabilityCovered(cached.ProductSpec, structuralSpecs)
		available := coverageValid && channelssvc.HasHealthyCachedRoute(cached.Routes, svc.isLogicalRouteBlocked)
		if intent != nil {
			resolvedIntent := *intent
			resolvedIntent.Options = channelssvc.MergeIntentDefaults(intent.Options, cached.Defaults)
			productMatch := MatchCapability(cached.ProductSpec, resolvedIntent)
			if !productMatch.Matched {
				continue
			}
			available = false
			if coverageValid {
				for _, route := range cached.Routes {
					if svc.isLogicalRouteBlocked(route) {
						continue
					}
					priceCompatible := cached.Model.PricePolicy != "channel" ||
						(channelssvc.ChannelModelHasCompatiblePriceTier(route.ChannelModel, resolvedIntent, route.CapabilitySpec) &&
							channelssvc.ChannelModelHasCompatibleCostTier(route.ChannelModel, resolvedIntent, route.CapabilitySpec))
					if cached.Model.PricePolicy == "unified" {
						priceCompatible = channelssvc.ChannelModelHasCompatibleCostTier(route.ChannelModel, resolvedIntent, route.CapabilitySpec)
					}
					if route.Route.Enabled && route.Route.Weight > 0 && MatchCapability(route.CapabilitySpec, resolvedIntent).Matched && priceCompatible {
						available = true
						break
					}
				}
			}
		}
		result = append(result, channelssvc.BuildPublicLogicalModel(cached, available))
	}
	return result, nil
}

// ResolveLogicalModel 将逻辑模型解析为符合意图的供应线路。
func (svc Service) ResolveLogicalModel(access UserGroupAccess, logicalModelID string, intent channelssvc.ModelRequestIntent) (*channelssvc.RoutedModel, error) {
	return svc.resolveLogicalModel(access, logicalModelID, intent, "", nil)
}

// ResolveLogicalModelExcluding 按排除线路集合解析逻辑模型，用于 Agent 重试时切换同逻辑模型备用路由。
func (svc Service) ResolveLogicalModelExcluding(access UserGroupAccess, logicalModelID string, intent channelssvc.ModelRequestIntent, excludeRouteIDs []string) (*channelssvc.RoutedModel, error) {
	exclude := make(map[string]bool, len(excludeRouteIDs))
	for _, id := range excludeRouteIDs {
		exclude[strings.TrimSpace(id)] = true
	}
	return svc.resolveLogicalModel(access, logicalModelID, intent, "", exclude)
}

func (svc Service) resolveLogicalModel(access UserGroupAccess, logicalModelID string, intent channelssvc.ModelRequestIntent, requiredRouteID string, excludeRouteIDs map[string]bool) (*channelssvc.RoutedModel, error) {
	snapshot, err := svc.getRouteCatalogSnapshot()
	if err != nil {
		return nil, err
	}
	cached, ok := snapshot.Models[strings.TrimSpace(logicalModelID)]
	if !ok {
		return nil, kernel.BadRequest("所选模型不可用")
	}
	intent = ResolveModelRequestIntent(cached.ProductSpec, intent, cached.Defaults)
	if parameters := cached.ProductSpec.ImageParameters; parameters != nil {
		if _, err := channelssvc.ResolveImageParameterValues(parameters, intent.Options); err != nil {
			return nil, err
		}
	}
	if match := MatchCapability(cached.ProductSpec, intent); !match.Matched {
		return nil, channelssvc.CapabilityMismatchError(match)
	}
	if requiredRouteID != "" {
		filtered := make([]channelssvc.CachedLogicalRoute, 0, 1)
		for _, route := range cached.Routes {
			if route.Route.ID == requiredRouteID {
				filtered = append(filtered, route)
				break
			}
		}
		cached.Routes = filtered
	}
	eligible := svc.eligibleLogicalRoutes(access, cached.Routes, intent, cached.Model.PricePolicy, excludeRouteIDs)
	if len(eligible) == 0 {
		return nil, kernel.BadRequest("当前模型暂时无法满足这组输入和参数")
	}
	selected := channelssvc.WeightedLogicalRoute(eligible)
	var priceTier *channelsdto.ChannelModelPriceTier
	switch cached.Model.PricePolicy {
	case "channel":
		priceTier = channelssvc.ChannelModelPriceTierForIntent(selected.ChannelModel, intent, selected.CapabilitySpec)
		if priceTier == nil {
			return nil, kernel.BadRequest("当前模型尚未配置所选规格的价格")
		}
		if !channelssvc.ChannelModelHasCompatibleCostTier(selected.ChannelModel, intent, selected.CapabilitySpec) {
			return nil, kernel.BadRequest("当前模型供应线路尚未配置所选规格的成本价")
		}
	case "unified":
		// 统一价模式仍需按实际线路确定成本价档，但该档位的销售售价不参与用户计价。
		priceTier = channelssvc.ChannelModelCostTierForIntent(selected.ChannelModel, intent, selected.CapabilitySpec)
		if priceTier == nil {
			return nil, kernel.BadRequest("当前模型供应线路尚未配置所选规格的成本价")
		}
	default:
		return nil, kernel.BadRequest("当前模型价格策略无效")
	}
	return &channelssvc.RoutedModel{
		LogicalModel: cached.Model, Revision: cached.Revision, Route: selected.Route,
		ChannelModel: selected.ChannelModel, CapabilitySpec: selected.CapabilitySpec,
		PriceTier: priceTier, Defaults: cached.Defaults, Intent: intent,
	}, nil
}

func accessAllowsChannel(access UserGroupAccess, channelID string) bool {
	if access.IsAdmin || access.AllChannels {
		return true
	}
	return access.AllowedChannels[strings.TrimSpace(channelID)]
}

func (svc Service) eligibleLogicalRoutes(access UserGroupAccess, routes []channelssvc.CachedLogicalRoute, intent channelssvc.ModelRequestIntent, pricePolicy string, excludeRouteIDs map[string]bool) []channelssvc.CachedLogicalRoute {
	eligible := make([]channelssvc.CachedLogicalRoute, 0, len(routes))
	maxPriority := math.MinInt
	for _, route := range routes {
		if !route.Route.Enabled || route.Route.Weight <= 0 {
			continue
		}
		if excludeRouteIDs != nil && excludeRouteIDs[strings.TrimSpace(route.Route.ID)] {
			continue
		}
		if svc.isLogicalRouteBlocked(route) {
			continue
		}
		if !accessAllowsChannel(access, route.ChannelModel.ChannelID) {
			continue
		}
		if match := MatchCapability(route.CapabilitySpec, intent); !match.Matched {
			continue
		}
		if pricePolicy == "channel" {
			if channelssvc.ChannelModelPriceTierForIntent(route.ChannelModel, intent, route.CapabilitySpec) == nil ||
				!channelssvc.ChannelModelHasCompatibleCostTier(route.ChannelModel, intent, route.CapabilitySpec) {
				continue
			}
		} else if pricePolicy == "unified" {
			if channelssvc.ChannelModelCostTierForIntent(route.ChannelModel, intent, route.CapabilitySpec) == nil {
				continue
			}
		} else {
			continue
		}
		if route.Route.Priority > maxPriority {
			eligible = eligible[:0]
			maxPriority = route.Route.Priority
		}
		if route.Route.Priority == maxPriority {
			eligible = append(eligible, route)
		}
	}
	return eligible
}

// groupLogicalModel 返回按分组过滤线路并换算价格后的副本，不修改共享路由快照。
func (svc Service) groupLogicalModel(access UserGroupAccess, cached channelssvc.CachedLogicalModel) (channelssvc.CachedLogicalModel, bool) {
	routes := make([]channelssvc.CachedLogicalRoute, 0, len(cached.Routes))
	for _, route := range cached.Routes {
		if !accessAllowsChannel(access, route.ChannelModel.ChannelID) {
			continue
		}
		if cached.Model.PricePolicy == "channel" {
			channelModel := route.ChannelModel
			tiers := make([]channelsdto.ChannelModelPriceTier, len(channelModel.PriceTiers))
			copy(tiers, channelModel.PriceTiers)
			skip := false
			for index := range tiers {
				pricing, prices, err := svc.groupTierPricesWithPolicy(access, &channelModel, &tiers[index], channelModel.ModelKey)
				if err != nil {
					skip = true
					break
				}
				if tiers[index].ImagePricing != nil {
					converted, err := billingrules.MapPrices(ToBillingImagePricing(tiers[index].ImagePricing), func(price int64) (int64, error) {
						value, err := svc.convertPrice(pricing.RateMicrocredits, price)
						if err != nil {
							return 0, err
						}
						return svc.effectiveCatalogPrice(value, pricing.MultiplierBPS), nil
					})
					if err != nil {
						return cached, false
					}
					tiers[index].ImagePricing = FromBillingImagePricing(converted)
				}
				tiers[index].UnitPriceMicrocredits = svc.effectiveCatalogPrice(prices.Unit, pricing.MultiplierBPS)
				tiers[index].InputTokenPriceMicrocredits = svc.effectiveCatalogPrice(prices.Input, pricing.MultiplierBPS)
				tiers[index].OutputTokenPriceMicrocredits = svc.effectiveCatalogPrice(prices.Output, pricing.MultiplierBPS)
				tiers[index].CachedTokenPriceMicrocredits = svc.effectiveCatalogPrice(prices.Cached, pricing.MultiplierBPS)
				tiers[index].CacheWriteTokenPriceMicrocredits = svc.effectiveCatalogPrice(prices.CacheWrite, pricing.MultiplierBPS)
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
		return cached, false
	}
	cached.Routes = routes
	if cached.Model.PricePolicy != "channel" {
		pricing, err := svc.groupPricing(access.UserID, "credits", cached.Model.Code)
		if err != nil {
			return cached, false
		}
		item := cached.Model
		if item.ImagePricing != nil {
			converted, err := billingrules.MapPrices(ToBillingImagePricing(item.ImagePricing), func(price int64) (int64, error) {
				return svc.effectiveCatalogPrice(price, pricing.MultiplierBPS), nil
			})
			if err != nil {
				return cached, false
			}
			item.ImagePricing = FromBillingImagePricing(converted)
		}
		item.UnitPriceMicrocredits = svc.effectiveCatalogPrice(item.UnitPriceMicrocredits, pricing.MultiplierBPS)
		item.InputPriceMicrocredits = svc.effectiveCatalogPrice(item.InputPriceMicrocredits, pricing.MultiplierBPS)
		item.OutputPriceMicrocredits = svc.effectiveCatalogPrice(item.OutputPriceMicrocredits, pricing.MultiplierBPS)
		item.CachedPriceMicrocredits = svc.effectiveCatalogPrice(item.CachedPriceMicrocredits, pricing.MultiplierBPS)
		item.CacheWritePriceMicrocredits = svc.effectiveCatalogPrice(item.CacheWritePriceMicrocredits, pricing.MultiplierBPS)
		item.ReferenceVideoUnitPriceMicrocredits = svc.effectiveCatalogPrice(item.ReferenceVideoUnitPriceMicrocredits, pricing.MultiplierBPS)
		item.ReferenceVideoOutputTokenPriceMicrocredits = svc.effectiveCatalogPrice(item.ReferenceVideoOutputTokenPriceMicrocredits, pricing.MultiplierBPS)
		cached.Model = item
	}
	return cached, true
}

func (svc Service) effectiveCatalogPrice(price int64, multiplierBPS int64) int64 {
	if price <= 0 {
		return price
	}
	amount, err := svc.creditAmount(price, 1, multiplierBPS)
	if err != nil {
		return price
	}
	return amount
}

type tierCreditPrices struct {
	Unit, Input, Output, Cached, CacheWrite int64
}

func (svc Service) groupTierPricesWithPolicy(access UserGroupAccess, item *channelsdto.ChannelModel, tier *channelsdto.ChannelModelPriceTier, modelKey string) (GroupPricing, tierCreditPrices, error) {
	pricing, err := svc.groupPricing(access.UserID, item.PriceCurrency, modelKey)
	if err != nil {
		return GroupPricing{}, tierCreditPrices{}, err
	}
	policyBPS := svc.creditPolicyMultiplier(modelKey)
	pricing.MultiplierBPS = svc.combineMultipliers(policyBPS, pricing.MultiplierBPS)
	var prices tierCreditPrices
	for _, pair := range []struct {
		source int64
		target *int64
	}{
		{tier.UnitPriceMicrocredits, &prices.Unit},
		{tier.InputTokenPriceMicrocredits, &prices.Input},
		{tier.OutputTokenPriceMicrocredits, &prices.Output},
		{tier.CachedTokenPriceMicrocredits, &prices.Cached},
		{tier.CacheWriteTokenPriceMicrocredits, &prices.CacheWrite},
	} {
		converted, convertErr := svc.convertPrice(pricing.RateMicrocredits, pair.source)
		if convertErr != nil {
			return GroupPricing{}, tierCreditPrices{}, convertErr
		}
		*pair.target = converted
	}
	return pricing, prices, nil
}
