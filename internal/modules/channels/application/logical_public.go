package application

import (
	"math"
	"strings"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/billingrules"
)

func (svc Service) isLogicalRouteBlocked(route channelssvc.CachedLogicalRoute) bool {
	if svc.deps.CircuitBreaker == nil {
		return false
	}
	return svc.deps.CircuitBreaker.IsRouteBlocked(svc.requestContext(), route)
}

func (svc Service) getRouteCatalogSnapshot() (*channelssvc.RouteSnapshot, error) {
	if svc.useDirectStore {
		return channelssvc.LoadRouteCatalog(svc.store)
	}
	return svc.deps.Catalog.Get(func() (*channelssvc.RouteSnapshot, error) { return channelssvc.LoadRouteCatalog(svc.store) })
}

// PublicLogicalModelsForUser 返回当前用户分组可见的前台模型目录。
func (svc Service) PublicLogicalModelsForUser(actor Actor, intent *channelssvc.ModelRequestIntent) ([]channelssvc.PublicLogicalModel, error) {
	access, err := svc.userGroupAccess(actor.ID)
	if err != nil {
		return nil, err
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
			rawUserVQ := intentOptionString(intent.Options, "vquality")
			resolvedIntent := *intent
			resolvedIntent.Options = channelssvc.MergeIntentDefaults(intent.Options, cached.Defaults)
			if intent.VideoDraft != nil {
				resolvedIntent = preserveRawUserVQuality(resolvedIntent, rawUserVQ)
			} else {
				productMatch := MatchCapability(cached.ProductSpec, resolvedIntent)
				if !productMatch.Matched {
					continue
				}
			}
			available = false
			if coverageValid {
				for _, route := range cached.Routes {
					if svc.isLogicalRouteBlocked(route) {
						continue
					}
					routeIntent := resolvedIntent
					if intent.VideoDraft != nil {
						var supported bool
						var draftErr error
						routeIntent, supported, draftErr = resolveRouteVideoDraftIntent(route, cached.ProductSpec, resolvedIntent, rawUserVQ)
						if !supported || draftErr != nil {
							continue
						}
						if !MatchCapability(cached.ProductSpec, routeIntent).Matched {
							continue
						}
					} else {
						routeIntent = channelssvc.NormalizeImageSizeIntent(route.CapabilitySpec, routeIntent)
					}
					priceCompatible := cached.Model.PricePolicy != "channel" ||
						(channelssvc.ChannelModelHasCompatiblePriceTier(route.ChannelModel, routeIntent, route.CapabilitySpec) &&
							channelssvc.ChannelModelHasCompatibleCostTier(route.ChannelModel, routeIntent, route.CapabilitySpec))
					if cached.Model.PricePolicy == "unified" {
						priceCompatible = channelssvc.ChannelModelHasCompatibleCostTier(route.ChannelModel, routeIntent, route.CapabilitySpec)
					}
					if route.Route.Enabled && route.Route.Weight > 0 && MatchCapability(route.CapabilitySpec, routeIntent).Matched && priceCompatible {
						available = true
						break
					}
				}
			}
		}
		publicModel := channelssvc.BuildPublicLogicalModel(cached, available)
		publicModel.VideoDraft = channelssvc.PublicLogicalVideoDraft(cached, svc.isLogicalRouteBlocked)
		if wfContract := channelssvc.PublicLogicalWorkflowContract(cached, svc.isLogicalRouteBlocked); wfContract != nil {
			publicModel.Protocol = wfContract.Protocol
			publicModel.Workflow = wfContract.Workflow
		}
		result = append(result, publicModel)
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
	rawUserVQuality := intentOptionString(intent.Options, "vquality")
	intent = channelssvc.ResolveModelRequestIntent(cached.ProductSpec, intent, cached.Defaults)
	if parameters := cached.ProductSpec.ImageParameters; parameters != nil {
		if _, err := channelssvc.ResolveImageParameterValues(parameters, intent.Options); err != nil {
			return nil, err
		}
	}
	requiredRouteID = strings.TrimSpace(requiredRouteID)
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
	if intent.VideoDraft != nil {
		if intent.VideoDraft.Create && strings.TrimSpace(intent.VideoDraft.TaskID) != "" {
			return nil, kernel.BadRequest("视频样片请求无效")
		}
		// 样片创建/升成片不得被 cached.Defaults["vquality"] 覆盖用户原始值；
		// 在确定 priceTierId 之前，先过滤仅保留支持 Draft 的候选线路并按权威目标分辨率归一化。
		baseIntent := preserveRawUserVQuality(intent, rawUserVQuality)
		return svc.resolveLogicalVideoDraftModel(access, cached, baseIntent, rawUserVQuality, requiredRouteID, excludeRouteIDs)
	}
	if match := MatchCapability(cached.ProductSpec, intent); !match.Matched {
		return nil, channelssvc.CapabilityMismatchError(match)
	}
	eligible := svc.eligibleLogicalRoutes(access, cached.Routes, intent, cached.Model.PricePolicy, excludeRouteIDs)
	if len(eligible) == 0 {
		return nil, kernel.BadRequest("当前模型暂时无法满足这组输入和参数")
	}
	selected := svc.pickEligibleLogicalRoute(cached.Model.ID, intent, eligible)
	return svc.finalizeLogicalRouteSelection(cached, selected, intent)
}

func (svc Service) resolveLogicalVideoDraftModel(access UserGroupAccess, cached channelssvc.CachedLogicalModel, baseIntent channelssvc.ModelRequestIntent, rawUserVQuality string, requiredRouteID string, excludeRouteIDs map[string]bool) (*channelssvc.RoutedModel, error) {
	if channelssvc.NormalizeCapability(cached.Model.Capability) != "video" {
		return nil, kernel.BadRequest("当前模型不支持视频样片模式")
	}
	if requiredRouteID != "" && len(cached.Routes) == 0 {
		return nil, kernel.BadRequest("原样片对应供应线路已停用、下线或不存在，无法继续样片操作")
	}
	eligible := make([]channelssvc.CachedLogicalRoute, 0, len(cached.Routes))
	resolvedByRoute := make(map[string]channelssvc.ModelRequestIntent, len(cached.Routes))
	maxPriority := math.MinInt
	hasDraftRoute := false
	hasConfiguredDraftRoute := false
	var firstDraftErr error
	var firstProductMismatch *channelssvc.CapabilityMatch

	for _, route := range cached.Routes {
		if channelssvc.CachedRouteVideoDraft(route, cached.ProductSpec) != nil {
			hasConfiguredDraftRoute = true
		}
		if !route.Route.Enabled || route.Route.Weight <= 0 {
			if requiredRouteID != "" {
				return nil, kernel.BadRequest("原样片对应供应线路已停用，无法继续样片操作")
			}
			continue
		}
		if excludeRouteIDs != nil && excludeRouteIDs[strings.TrimSpace(route.Route.ID)] {
			if requiredRouteID != "" {
				return nil, kernel.BadRequest("原样片对应供应线路当前不可用，请稍后重试")
			}
			continue
		}
		if svc.isLogicalRouteBlocked(route) {
			if requiredRouteID != "" {
				return nil, kernel.BadRequest("原样片对应供应线路当前处于故障熔断中，请稍后重试")
			}
			continue
		}
		if !accessAllowsChannel(access, route.ChannelModel.ChannelID) {
			if requiredRouteID != "" {
				return nil, kernel.BadRequest("当前账号分组无权使用原样片对应供应线路")
			}
			continue
		}
		routeIntent, supported, draftErr := resolveRouteVideoDraftIntent(route, cached.ProductSpec, baseIntent, rawUserVQuality)
		if !supported {
			continue
		}
		hasDraftRoute = true
		if draftErr != nil {
			if firstDraftErr == nil {
				firstDraftErr = draftErr
			}
			continue
		}
		if match := MatchCapability(cached.ProductSpec, routeIntent); !match.Matched {
			if firstProductMismatch == nil {
				copyMatch := match
				firstProductMismatch = &copyMatch
			}
			continue
		}
		if match := MatchCapability(route.CapabilitySpec, routeIntent); !match.Matched {
			continue
		}
		if !logicalRoutePriceCompatible(route, routeIntent, cached.Model.PricePolicy) {
			continue
		}
		resolvedByRoute[route.Route.ID] = routeIntent
		if route.Route.Priority > maxPriority {
			eligible = eligible[:0]
			maxPriority = route.Route.Priority
		}
		if route.Route.Priority == maxPriority {
			eligible = append(eligible, route)
		}
	}
	if len(eligible) == 0 {
		if !hasDraftRoute {
			if hasConfiguredDraftRoute {
				return nil, kernel.BadRequest("当前模型支持视频样片模式的供应线路暂不可用，请稍后重试")
			}
			return nil, kernel.BadRequest("当前模型不支持视频样片模式")
		}
		if firstDraftErr != nil {
			return nil, firstDraftErr
		}
		if firstProductMismatch != nil {
			return nil, channelssvc.CapabilityMismatchError(*firstProductMismatch)
		}
		return nil, kernel.BadRequest("当前模型暂时无法满足这组输入和参数")
	}
	selected := svc.pickEligibleLogicalRoute(cached.Model.ID, baseIntent, eligible)
	return svc.finalizeLogicalRouteSelection(cached, selected, resolvedByRoute[selected.Route.ID])
}

// pickEligibleLogicalRoute 在当前最高优先级可用池中选择最终线路：
// 开启渠道亲和且携带有效 AffinityKey 时优先命中上次成功的同池线路，否则回退加权随机。
func (svc Service) pickEligibleLogicalRoute(logicalModelID string, intent channelssvc.ModelRequestIntent, eligible []channelssvc.CachedLogicalRoute) channelssvc.CachedLogicalRoute {
	if len(eligible) == 1 {
		return eligible[0]
	}
	affinityKey := strings.TrimSpace(intent.AffinityKey)
	if affinityKey != "" && svc.deps.RouteAffinity != nil && svc.deps.PolicyHolder != nil && svc.deps.PolicyHolder.Policy().AffinityEnabled {
		if preferredRouteID := svc.deps.RouteAffinity.Lookup(svc.requestContext(), logicalModelID, affinityKey); preferredRouteID != "" {
			for _, candidate := range eligible {
				if candidate.Route.ID == preferredRouteID {
					return candidate
				}
			}
		}
	}
	return channelssvc.WeightedLogicalRoute(eligible)
}

func logicalRoutePriceCompatible(route channelssvc.CachedLogicalRoute, intent channelssvc.ModelRequestIntent, pricePolicy string) bool {
	switch pricePolicy {
	case "channel":
		return channelssvc.ChannelModelPriceTierForIntent(route.ChannelModel, intent, route.CapabilitySpec) != nil &&
			channelssvc.ChannelModelHasCompatibleCostTier(route.ChannelModel, intent, route.CapabilitySpec)
	case "unified":
		return channelssvc.ChannelModelCostTierForIntent(route.ChannelModel, intent, route.CapabilitySpec) != nil
	default:
		return false
	}
}

func (svc Service) finalizeLogicalRouteSelection(cached channelssvc.CachedLogicalModel, selected channelssvc.CachedLogicalRoute, intent channelssvc.ModelRequestIntent) (*channelssvc.RoutedModel, error) {
	routeIntent := channelssvc.NormalizeImageSizeIntent(selected.CapabilitySpec, intent)
	var priceTier *channelsdto.ChannelModelPriceTier
	switch cached.Model.PricePolicy {
	case "channel":
		priceTier = channelssvc.ChannelModelPriceTierForIntent(selected.ChannelModel, routeIntent, selected.CapabilitySpec)
		if priceTier == nil {
			return nil, kernel.BadRequest("当前模型尚未配置所选规格的价格")
		}
		if !channelssvc.ChannelModelHasCompatibleCostTier(selected.ChannelModel, routeIntent, selected.CapabilitySpec) {
			return nil, kernel.BadRequest("当前模型供应线路尚未配置所选规格的成本价")
		}
	case "unified":
		// 统一价模式仍需按实际线路确定成本价档，但该档位的销售售价不参与用户计价。
		priceTier = channelssvc.ChannelModelCostTierForIntent(selected.ChannelModel, routeIntent, selected.CapabilitySpec)
		if priceTier == nil {
			return nil, kernel.BadRequest("当前模型供应线路尚未配置所选规格的成本价")
		}
	default:
		return nil, kernel.BadRequest("当前模型价格策略无效")
	}
	return &channelssvc.RoutedModel{
		LogicalModel: cached.Model, Revision: cached.Revision, Route: selected.Route,
		ChannelModel: selected.ChannelModel, CapabilitySpec: selected.CapabilitySpec,
		PriceTier: priceTier, Defaults: cached.Defaults, Intent: routeIntent,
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
		routeIntent := channelssvc.NormalizeImageSizeIntent(route.CapabilitySpec, intent)
		if match := MatchCapability(route.CapabilitySpec, routeIntent); !match.Matched {
			continue
		}
		if pricePolicy == "channel" {
			if channelssvc.ChannelModelPriceTierForIntent(route.ChannelModel, routeIntent, route.CapabilitySpec) == nil ||
				!channelssvc.ChannelModelHasCompatibleCostTier(route.ChannelModel, routeIntent, route.CapabilitySpec) {
				continue
			}
		} else if pricePolicy == "unified" {
			if channelssvc.ChannelModelCostTierForIntent(route.ChannelModel, routeIntent, route.CapabilitySpec) == nil {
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
