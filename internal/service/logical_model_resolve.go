package service

import (
	"log"
	"math"
	"strings"
	"sync"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

var (
	routeCatalogMu            sync.RWMutex
	routeCatalog              *routeCatalogSnapshot
	routeCatalogVersion       int64
	routeCatalogTTL           = 30 * time.Second
	routeCatalogMaxStale      = 5 * time.Minute
	routeCatalogRefreshMu     sync.Mutex
	routeCatalogRefreshError  error
	routeCatalogRetryAt       time.Time
)

func invalidateRouteCatalog() {
	routeCatalogMu.Lock()
	routeCatalog = nil
	routeCatalogVersion++
	routeCatalogMu.Unlock()
}

func routeCatalogSnapshotCurrent() (*routeCatalogSnapshot, error) {
	now := time.Now()
	version := currentRouteCatalogVersion()
	routeCatalogMu.RLock()
	snapshot := routeCatalog
	if snapshot != nil && now.Sub(snapshot.LoadedAt) < routeCatalogTTL && snapshot.CatalogVersion == version {
		routeCatalogMu.RUnlock()
		return snapshot, nil
	}
	routeCatalogMu.RUnlock()

	routeCatalogRefreshMu.Lock()
	defer routeCatalogRefreshMu.Unlock()
	now = time.Now()
	version = currentRouteCatalogVersion()
	routeCatalogMu.RLock()
	snapshot = routeCatalog
	if snapshot != nil && now.Sub(snapshot.LoadedAt) < routeCatalogTTL && snapshot.CatalogVersion == version {
		routeCatalogMu.RUnlock()
		return snapshot, nil
	}
	routeCatalogMu.RUnlock()

	if routeCatalogRefreshError != nil && now.Before(routeCatalogRetryAt) {
		if snapshot != nil && snapshot.CatalogVersion == version && now.Sub(snapshot.LoadedAt) <= routeCatalogMaxStale {
			return snapshot, nil
		}
		return nil, routeCatalogRefreshError
	}
	loaded, err := loadRouteCatalog()
	if err != nil {
		routeCatalogRefreshError = err
		routeCatalogRetryAt = time.Now().Add(2 * time.Second)
		if snapshot != nil && snapshot.CatalogVersion == version && now.Sub(snapshot.LoadedAt) <= routeCatalogMaxStale {
			return snapshot, nil
		}
		return nil, err
	}
	routeCatalogRefreshError = nil
	routeCatalogRetryAt = time.Time{}
	routeCatalogMu.Lock()
	routeCatalog = loaded
	routeCatalogMu.Unlock()
	return loaded, nil
}

func currentRouteCatalogVersion() int64 {
	routeCatalogMu.RLock()
	defer routeCatalogMu.RUnlock()
	return routeCatalogVersion
}

func loadRouteCatalog() (*routeCatalogSnapshot, error) {
	items, err := repository.ListLogicalModels(false)
	if err != nil {
		return nil, err
	}
	snapshot := &routeCatalogSnapshot{
		LoadedAt:       time.Now(),
		CatalogVersion: currentRouteCatalogVersion(),
		Models:         make(map[string]cachedLogicalModel),
		Ordered:        make([]string, 0, len(items)),
	}
	for _, item := range items {
		if !item.Enabled {
			continue
		}
		graph, err := repository.LoadLogicalModelGraphByID(item.ID)
		if err != nil {
			return nil, err
		}
		if graph == nil || strings.TrimSpace(graph.Revision.ID) == "" {
			log.Printf("logical model omitted from route catalog id=%s: graph unavailable", item.ID)
			continue
		}
		if strings.TrimSpace(graph.Revision.CapabilitySpecJSON) == "" {
			log.Printf("logical model omitted from route catalog id=%s: empty capability spec", item.ID)
			continue
		}
		productSpec, decodeErr := DecodeCapabilitySpec(graph.Revision.CapabilitySpecJSON)
		if decodeErr != nil {
			log.Printf("logical model omitted from route catalog id=%s: invalid product capability: %v", item.ID, decodeErr)
			continue
		}
		pricePolicy := model.NormalizePricePolicy(item.PricePolicy)
		cached := cachedLogicalModel{Model: item, Revision: graph.Revision, ProductSpec: productSpec, Defaults: map[string]any{}}
		for _, route := range graph.Routes {
			channelModel, ok := graph.ChannelModels[route.ChannelModelID]
			if !ok || !channelModel.Enabled {
				continue
			}
			channel, found, channelErr := repository.GetModelChannel(channelModel.ChannelID)
			if channelErr != nil {
				return nil, channelErr
			}
			if !found || !channel.Enabled {
				continue
			}
			if err := repository.AttachChannelModelPriceTiers(&channelModel); err != nil {
				return nil, err
			}
			if pricePolicy == model.PricePolicyUnified && item.BillingMode == model.BillingModeToken && !supportsTokenBilling(item.Capability, channelModel.Protocol) {
				continue
			}
			if pricePolicy == model.PricePolicyChannel && !channelModelHasActivePriceTier(channelModel) {
				continue
			}
			capabilitySpec, specErr := channelModelCapabilitySpec(channelModel)
			if specErr != nil {
				log.Printf("logical route omitted from catalog route_id=%s channel_model_id=%s: invalid capability: %v", route.ID, channelModel.ID, specErr)
				continue
			}
			cached.Routes = append(cached.Routes, cachedLogicalRoute{Route: route, CapabilitySpec: capabilitySpec, ChannelModel: channelModel})
		}
		productSpec = capabilitySpecWithRoutePresets(productSpec, enabledLogicalRouteSpecs(cached.Routes))
		defaultsJSON := graph.Revision.DefaultOptionsJSON
		if strings.TrimSpace(defaultsJSON) == "" {
			defaultsJSON = "{}"
		}
		defaults, defaultsErr := decodeLogicalDefaults(defaultsJSON, productSpec)
		if defaultsErr != nil {
			log.Printf("logical model omitted from route catalog id=%s: invalid defaults: %v", item.ID, defaultsErr)
			continue
		}
		cached.ProductSpec = productSpec
		cached.Defaults = defaults
		snapshot.Models[item.ID] = cached
		snapshot.Ordered = append(snapshot.Ordered, item.ID)
	}
	return snapshot, nil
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

func capabilitySpecWithRoutePresets(spec CapabilitySpec, routes []CapabilitySpec) CapabilitySpec {
	if normalizeCapability(spec.Capability) == "image" {
		for _, route := range routes {
			if len(route.ImageParameters) > 0 {
				return effectiveImageParameterSpec(spec, routes)
			}
		}
	}
	result := spec
	result.Options = make(map[string]OptionConstraint, len(spec.Options))
	for name, constraint := range spec.Options {
		if !isWildcardOptionConstraint(constraint) {
			result.Options[name] = constraint
			continue
		}
		values := append([]any(nil), constraint.Values...)
		seen := make(map[string]bool, len(values))
		for _, value := range values {
			seen[normalizedScalar(value)] = true
		}
		for _, route := range routes {
			for _, value := range route.Options[name].Values {
				key := normalizedScalar(value)
				if key != "" && !seen[key] {
					seen[key] = true
					values = append(values, value)
				}
			}
		}
		result.Options[name] = OptionConstraint{Values: values}
	}
	if merged := mergeCapabilityImageSize(append([]CapabilitySpec{spec}, routes...)); merged != nil {
		if result.ImageSize == nil {
			result.ImageSize = merged
		} else {
			restored := *result.ImageSize
			if restored.Parameter == "" {
				restored.Parameter = merged.Parameter
			}
			if !restored.AllowCustom {
				restored.AllowCustom = merged.AllowCustom
			}
			restored.Presets = merged.Presets
			result.ImageSize = &restored
		}
	}
	return result
}

func mergeCapabilityImageSize(specs []CapabilitySpec) *CapabilityImageSize {
	var result *CapabilityImageSize
	seen := map[string]bool{}
	for _, spec := range specs {
		part := spec.ImageSize
		if part == nil {
			continue
		}
		if result == nil {
			result = &CapabilityImageSize{Parameter: part.Parameter, AllowCustom: part.AllowCustom}
		} else {
			if result.Parameter != "aspect_ratio" && part.Parameter == "aspect_ratio" {
				result.Parameter = "aspect_ratio"
			} else if result.Parameter == "" {
				result.Parameter = part.Parameter
			}
			result.AllowCustom = result.AllowCustom || part.AllowCustom
		}
		for _, preset := range part.Presets {
			key := preset.Tier + ":" + preset.Ratio + ":" + preset.Size
			if key == "::" || seen[key] {
				continue
			}
			seen[key] = true
			result.Presets = append(result.Presets, preset)
		}
	}
	return result
}

// ResolveLogicalModel 将创作意图解析为一次可执行的路由快照。
func ResolveLogicalModel(user model.User, isAdmin bool, logicalModelID string, intent ModelRequestIntent) (*RoutedModel, error) {
	return resolveLogicalModel(user, isAdmin, logicalModelID, intent, "")
}

func resolveLogicalModel(user model.User, isAdmin bool, logicalModelID string, intent ModelRequestIntent, requiredRouteID string) (*RoutedModel, error) {
	snapshot, err := routeCatalogSnapshotCurrent()
	if err != nil {
		return nil, err
	}
	cached, ok := snapshot.Models[strings.TrimSpace(logicalModelID)]
	if !ok {
		return nil, BadAuthRequest("所选模型不可用")
	}
	intent = resolveModelRequestIntent(cached.ProductSpec, intent, cached.Defaults)
	if parameters := cached.ProductSpec.ImageParameters; parameters != nil {
		if _, err := resolveImageParameterValues(parameters, intent.Options); err != nil {
			return nil, err
		}
	}
	if match := MatchCapability(cached.ProductSpec, intent); !match.Matched {
		return nil, modelCapabilityMismatchError(match)
	}
	routes := cached.Routes
	if requiredRouteID != "" {
		filtered := make([]cachedLogicalRoute, 0, 1)
		for _, route := range routes {
			if route.Route.ID == requiredRouteID {
				filtered = append(filtered, route)
				break
			}
		}
		routes = filtered
	}
	pricePolicy := model.NormalizePricePolicy(cached.Model.PricePolicy)
	eligible := eligibleLogicalRoutes(user, isAdmin, routes, intent, nil, pricePolicy == model.PricePolicyChannel)
	if len(eligible) == 0 {
		return nil, BadAuthRequest("当前模型暂时无法满足这组输入和参数")
	}
	selected := weightedCachedRoute(eligible)
	var priceTier *model.ChannelModelPriceTier
	if pricePolicy == model.PricePolicyChannel {
		priceTier = channelModelPriceTierForIntent(selected.ChannelModel, intent, selected.CapabilitySpec)
		if priceTier == nil {
			return nil, BadAuthRequest("当前模型尚未配置所选规格的价格")
		}
	}
	return &RoutedModel{
		LogicalModel:   cached.Model,
		Revision:       cached.Revision,
		Route:          selected.Route,
		ChannelModel:   selected.ChannelModel,
		CapabilitySpec: selected.CapabilitySpec,
		PriceTier:      priceTier,
		Defaults:       cached.Defaults,
		Intent:         intent,
	}, nil
}

func eligibleLogicalRoutes(user model.User, isAdmin bool, routes []cachedLogicalRoute, intent ModelRequestIntent, tried map[string]bool, requirePriceTier bool) []cachedLogicalRoute {
	eligible := make([]cachedLogicalRoute, 0, len(routes))
	maxPriority := math.MinInt
	for _, route := range routes {
		if !route.Route.Enabled || route.Route.Weight <= 0 || tried[route.Route.ID] {
			continue
		}
		if err := RequireUserChannelAccess(user, route.ChannelModel.ChannelID, isAdmin); err != nil {
			if channelAccessDenied(err) {
				continue
			}
			continue
		}
		if match := MatchCapability(route.CapabilitySpec, intent); !match.Matched {
			continue
		}
		if requirePriceTier && channelModelPriceTierForIntent(route.ChannelModel, intent, route.CapabilitySpec) == nil {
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

func weightedCachedRoute(routes []cachedLogicalRoute) cachedLogicalRoute {
	if len(routes) == 0 {
		return cachedLogicalRoute{}
	}
	pool := make([]RoutedChannelSelection, 0, len(routes))
	for _, route := range routes {
		pool = append(pool, RoutedChannelSelection{Route: route.Route, ChannelModel: route.ChannelModel})
	}
	picked, err := weightedRoutePick(pool)
	if err != nil {
		return routes[0]
	}
	for _, route := range routes {
		if route.Route.ID == picked.Route.ID {
			return route
		}
	}
	return routes[0]
}

func modelCapabilityMismatchError(match CapabilityMatch) error {
	if len(match.Reasons) == 0 {
		return BadAuthRequest("当前模型不支持这组输入和参数")
	}
	return BadAuthRequest(match.Reasons[0])
}
