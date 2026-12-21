package application

import (
	"math"
	"strings"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsservice "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/shared/billingrules"
)

func (svc Service) getRouteCatalogSnapshot() (*channelssvc.RouteSnapshot, error) {
	return svc.catalog.Get(func() (*channelssvc.RouteSnapshot, error) { return channelssvc.LoadRouteCatalog(svc.store) })
}

// PublicLogicalModelsForUser 返回当前用户分组可见的前台模型目录。
func (svc Service) PublicLogicalModelsForUser(actor Actor, intent *channelssvc.ModelRequestIntent) ([]channelssvc.PublicLogicalModel, error) {
	access, err := svc.userGroupAccess(actor.ID)
	if err != nil {
		return nil, settingsservice.BadRequest("用户不存在")
	}
	return svc.PublicLogicalModels(access, intent)
}

// PublicLogicalModels 只发布当前分组可用渠道上的线路；价格按分组换算为实际扣费的微积分。
func (svc Service) PublicLogicalModels(access UserGroupAccess, intent *channelssvc.ModelRequestIntent) ([]channelssvc.PublicLogicalModel, error) {
	if access.UserID == "" && access.GroupCode == "" {
		return nil, settingsservice.BadRequest("请先登录")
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
		available := coverageValid && channelssvc.HasHealthyCachedRoute(cached.Routes)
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
					priceCompatible := cached.Model.PricePolicy != "channel" || channelssvc.ChannelModelHasCompatiblePriceTier(route.ChannelModel, resolvedIntent, route.CapabilitySpec)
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
	return svc.resolveLogicalModel(access, logicalModelID, intent, "")
}

func (svc Service) resolveLogicalModel(access UserGroupAccess, logicalModelID string, intent channelssvc.ModelRequestIntent, requiredRouteID string) (*channelssvc.RoutedModel, error) {
	snapshot, err := svc.getRouteCatalogSnapshot()
	if err != nil {
		return nil, err
	}
	cached, ok := snapshot.Models[strings.TrimSpace(logicalModelID)]
	if !ok {
		return nil, settingsservice.BadRequest("所选模型不可用")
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
	eligible := eligibleLogicalRoutes(access, cached.Routes, intent, cached.Model.PricePolicy == "channel")
	if len(eligible) == 0 {
		return nil, settingsservice.BadRequest("当前模型暂时无法满足这组输入和参数")
	}
	selected := channelssvc.WeightedLogicalRoute(eligible)
	var priceTier *channelsdto.ChannelModelPriceTier
	if cached.Model.PricePolicy == "channel" {
		priceTier = channelssvc.ChannelModelPriceTierForIntent(selected.ChannelModel, intent, selected.CapabilitySpec)
		if priceTier == nil {
			return nil, settingsservice.BadRequest("当前模型尚未配置所选规格的价格")
		}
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

func eligibleLogicalRoutes(access UserGroupAccess, routes []channelssvc.CachedLogicalRoute, intent channelssvc.ModelRequestIntent, requirePriceTier bool) []channelssvc.CachedLogicalRoute {
	eligible := make([]channelssvc.CachedLogicalRoute, 0, len(routes))
	maxPriority := math.MinInt
	for _, route := range routes {
		if !route.Route.Enabled || route.Route.Weight <= 0 {
			continue
		}
		if !accessAllowsChannel(access, route.ChannelModel.ChannelID) {
			continue
		}
		if match := MatchCapability(route.CapabilitySpec, intent); !match.Matched {
			continue
		}
		if requirePriceTier && channelssvc.ChannelModelPriceTierForIntent(route.ChannelModel, intent, route.CapabilitySpec) == nil {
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
