package service

import (
	cryptorand "crypto/rand"
	"encoding/binary"
	"log"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const (
	routeCatalogTTL      = 30 * time.Second
	routeCatalogMaxStale = 5 * time.Minute
)

var (
	routeCatalogMu           sync.RWMutex
	routeCatalogRefreshMu    sync.Mutex
	routeCatalog             *routeCatalogSnapshot
	routeCatalogVersion      int64
	routeCatalogRefreshError error
	routeCatalogRetryAt      time.Time
)

type cachedLogicalModel struct {
	Model       model.LogicalModel
	Revision    model.LogicalModelRevision
	ProductSpec CapabilitySpec
	Defaults    map[string]any
	Routes      []cachedLogicalRoute
}

type cachedLogicalRoute struct {
	Route          model.LogicalModelRoute
	CapabilitySpec CapabilitySpec
	ChannelModel   model.ChannelModel
}

type routeCatalogSnapshot struct {
	LoadedAt       time.Time
	CatalogVersion int64
	Models         map[string]cachedLogicalModel
	Ordered        []string
}

type RoutedModel struct {
	LogicalModel   model.LogicalModel
	Revision       model.LogicalModelRevision
	Route          model.LogicalModelRoute
	ChannelModel   model.ChannelModel
	CapabilitySpec CapabilitySpec
	PriceTier      *model.ChannelModelPriceTier
	Defaults       map[string]any
	Intent         ModelRequestIntent
}

func invalidateRouteCatalog() {
	routeCatalogMu.Lock()
	routeCatalog = nil
	routeCatalogVersion++
	routeCatalogRefreshError = nil
	routeCatalogRetryAt = time.Time{}
	routeCatalogMu.Unlock()
}

func getRouteCatalogSnapshot() (*routeCatalogSnapshot, error) {
	now := time.Now()
	version := routeCatalogVersion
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
	version = routeCatalogVersion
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
		log.Printf("logical model route catalog refresh failed: %v", err)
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

func loadRouteCatalog() (*routeCatalogSnapshot, error) {
	items, err := repository.ListLogicalModels(false)
	if err != nil {
		return nil, err
	}
	snapshot := &routeCatalogSnapshot{
		LoadedAt:       time.Now(),
		CatalogVersion: routeCatalogVersion,
		Models:         make(map[string]cachedLogicalModel, len(items)),
		Ordered:        make([]string, 0, len(items)),
	}
	graphs, err := repository.LogicalModelGraphs(items, false)
	if err != nil {
		return nil, err
	}
	systemChannelIDs := make([]string, 0)
	for _, graph := range graphs {
		if graph == nil {
			continue
		}
		for _, channelModel := range graph.ChannelModels {
			systemChannelIDs = append(systemChannelIDs, channelModel.ChannelID)
		}
	}
	systemChannels, err := repository.SystemChannelsByIDs(systemChannelIDs, false)
	if err != nil {
		return nil, err
	}
	enabledSystemChannels := make(map[string]bool, len(systemChannels))
	for _, channel := range systemChannels {
		enabledSystemChannels[channel.ID] = true
	}
	for _, item := range items {
		graph := graphs[item.ID]
		if graph == nil || graph.Revision == nil {
			continue
		}
		productSpec, decodeErr := DecodeCapabilitySpec(graph.Revision.CapabilitySpecJSON)
		if decodeErr != nil {
			log.Printf("logical model omitted from route catalog id=%s: %v", item.ID, decodeErr)
			continue
		}
		channelModelByID := make(map[string]model.ChannelModel, len(graph.ChannelModels))
		for _, channelModel := range graph.ChannelModels {
			channelModelByID[channelModel.ID] = channelModel
		}
		cached := cachedLogicalModel{Model: item, Revision: *graph.Revision, ProductSpec: productSpec, Defaults: map[string]any{}}
		for _, route := range graph.Routes {
			channelModel, ok := channelModelByID[route.ChannelModelID]
			if !ok || !channelModel.Enabled || !enabledSystemChannels[channelModel.ChannelID] {
				continue
			}
			if item.PricePolicy == "unified" && item.BillingMode == "token" && !supportsTokenBilling(item.Capability, channelModel.Protocol) {
				continue
			}
			if item.PricePolicy == "channel" && !channelModelHasActivePriceTier(channelModel) {
				continue
			}
			capabilitySpec, specErr := channelModelCapabilitySpec(channelModel)
			if specErr != nil {
				continue
			}
			cached.Routes = append(cached.Routes, cachedLogicalRoute{Route: route, CapabilitySpec: capabilitySpec, ChannelModel: channelModel})
		}
		productSpec = capabilitySpecWithRoutePresets(productSpec, enabledLogicalRouteSpecs(cached.Routes))
		defaults, defaultsErr := decodeLogicalDefaults(graph.Revision.DefaultOptionsJSON, productSpec)
		if defaultsErr != nil {
			continue
		}
		cached.ProductSpec = productSpec
		cached.Defaults = defaults
		snapshot.Models[item.ID] = cached
		snapshot.Ordered = append(snapshot.Ordered, item.ID)
	}
	return snapshot, nil
}

func ResolveLogicalModel(access *logicalGroupAccess, logicalModelID string, intent ModelRequestIntent) (*RoutedModel, error) {
	return resolveLogicalModel(access, logicalModelID, intent, "")
}

func resolveLogicalModel(access *logicalGroupAccess, logicalModelID string, intent ModelRequestIntent, requiredRouteID string) (*RoutedModel, error) {
	snapshot, err := getRouteCatalogSnapshot()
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
		return nil, capabilityMismatchError(match)
	}
	if requiredRouteID != "" {
		filtered := make([]cachedLogicalRoute, 0, 1)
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
		return nil, BadAuthRequest("当前模型暂时无法满足这组输入和参数")
	}
	selected := weightedLogicalRoute(eligible)
	var priceTier *model.ChannelModelPriceTier
	if cached.Model.PricePolicy == "channel" {
		priceTier = channelModelPriceTierForIntent(selected.ChannelModel, intent, selected.CapabilitySpec)
		if priceTier == nil {
			return nil, BadAuthRequest("当前模型尚未配置所选规格的价格")
		}
	}
	return &RoutedModel{
		LogicalModel: cached.Model, Revision: cached.Revision, Route: selected.Route,
		ChannelModel: selected.ChannelModel, CapabilitySpec: selected.CapabilitySpec,
		PriceTier: priceTier, Defaults: cached.Defaults, Intent: intent,
	}, nil
}

func eligibleLogicalRoutes(access *logicalGroupAccess, routes []cachedLogicalRoute, intent ModelRequestIntent, requirePriceTier bool) []cachedLogicalRoute {
	eligible := make([]cachedLogicalRoute, 0, len(routes))
	maxPriority := math.MinInt
	for _, route := range routes {
		if !route.Route.Enabled || route.Route.Weight <= 0 || logicalRouteBlocked(route) {
			continue
		}
		if access != nil && !access.allowsChannel(route.ChannelModel.ChannelID) {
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

func logicalRouteBlocked(route cachedLogicalRoute) bool {
	return false
}

func weightedLogicalRoute(routes []cachedLogicalRoute) cachedLogicalRoute {
	if len(routes) == 1 {
		return routes[0]
	}
	var total int64
	for _, route := range routes {
		total += int64(route.Route.Weight)
	}
	if total <= 0 {
		return routes[0]
	}
	var raw [8]byte
	if _, err := cryptorand.Read(raw[:]); err != nil {
		return routes[0]
	}
	totalUnsigned := uint64(total)
	threshold := -totalUnsigned % totalUnsigned
	randomValue := binary.LittleEndian.Uint64(raw[:])
	for randomValue < threshold {
		if _, err := cryptorand.Read(raw[:]); err != nil {
			return routes[0]
		}
		randomValue = binary.LittleEndian.Uint64(raw[:])
	}
	pick := int64(randomValue % totalUnsigned)
	for _, route := range routes {
		if pick < int64(route.Route.Weight) {
			return route
		}
		pick -= int64(route.Route.Weight)
	}
	return routes[len(routes)-1]
}

func sortedRouteDiagnostics(routes []cachedLogicalRoute, intent ModelRequestIntent) []RouteSimulationCandidate {
	result := make([]RouteSimulationCandidate, 0, len(routes))
	poolPriority := math.MinInt
	for _, route := range routes {
		match := MatchCapability(route.CapabilitySpec, intent)
		blocked := logicalRouteBlocked(route)
		if route.Route.Enabled && route.Route.Weight > 0 && match.Matched && !blocked && route.Route.Priority > poolPriority {
			poolPriority = route.Route.Priority
		}
		result = append(result, RouteSimulationCandidate{
			RouteID: route.Route.ID, ChannelModelID: route.ChannelModel.ID,
			ChannelModelKey: route.ChannelModel.ModelKey, ChannelModelName: route.ChannelModel.DisplayName,
			Priority: route.Route.Priority, Weight: route.Route.Weight, Enabled: route.Route.Enabled,
			Matched: match.Matched, Blocked: blocked, Reasons: match.Reasons,
		})
	}
	for index := range result {
		result[index].InPool = result[index].Enabled && result[index].Weight > 0 && result[index].Matched && !result[index].Blocked && result[index].Priority == poolPriority
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Priority > result[j].Priority })
	return result
}
