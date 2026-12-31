package service

import (
	"fmt"
	"log/slog"
	channelsrepository "mfncanvas/internal/modules/channels/repository"

	gorm "gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"

	cryptorand "crypto/rand"
	"encoding/binary"
	"time"
)

type CachedLogicalModel struct {
	Model       channelsdto.LogicalModel
	Revision    channelsdto.LogicalModelRevision
	ProductSpec CapabilitySpec
	Defaults    map[string]any
	Routes      []CachedLogicalRoute
}

type CachedLogicalRoute struct {
	Route            channelsdto.LogicalModelRoute
	CapabilitySpec   CapabilitySpec
	ChannelModel     channelsdto.ChannelModel
	VideoDraft       *VideoDraftCapability
	WorkflowContract *RouteWorkflowContract
	ActiveKeyIDs     []string
	AllKeysExhausted bool
}

type RouteSnapshot struct {
	LoadedAt time.Time

	Models  map[string]CachedLogicalModel
	Ordered []string
}

type RoutedModel struct {
	LogicalModel   channelsdto.LogicalModel
	Revision       channelsdto.LogicalModelRevision
	Route          channelsdto.LogicalModelRoute
	ChannelModel   channelsdto.ChannelModel
	CapabilitySpec CapabilitySpec
	PriceTier      *channelsdto.ChannelModelPriceTier
	Defaults       map[string]any
	Intent         ModelRequestIntent
}

func LoadRouteCatalog(store *gorm.DB) (*RouteSnapshot, error) {
	items, err := channelsrepository.NewStore(store).ListLogicalModels(false)
	if err != nil {
		return nil, err
	}
	snapshot := &RouteSnapshot{
		LoadedAt: time.Now(),
		Models:   make(map[string]CachedLogicalModel, len(items)),
		Ordered:  make([]string, 0, len(items)),
	}
	graphs, err := channelsrepository.NewStore(store).LogicalModelGraphs(items, false)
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
	systemChannels, err := channelsrepository.NewStore(store).SystemChannelsByIDs(systemChannelIDs, false)
	if err != nil {
		return nil, err
	}
	enabledSystemChannels := make(map[string]bool, len(systemChannels))
	enabledChannelIDs := make([]string, 0, len(systemChannels))
	for _, channel := range systemChannels {
		enabledSystemChannels[channel.ID] = true
		enabledChannelIDs = append(enabledChannelIDs, channel.ID)
	}
	activeKeyIDsByChannel, configuredKeysByChannel, err := channelsrepository.NewStore(store).ActiveKeyIDsByChannelIDs(enabledChannelIDs)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		graph := graphs[item.ID]
		if graph == nil || graph.Revision == nil {
			continue
		}
		productSpec, decodeErr := DecodeCapabilitySpec(graph.Revision.CapabilitySpecJSON)
		if decodeErr != nil {
			slog.Warn(fmt.Sprintf("logical model omitted from route catalog id=%s: %v", item.ID, decodeErr))
			continue
		}
		channelModelByID := make(map[string]channelsdto.ChannelModel, len(graph.ChannelModels))
		for _, channelModel := range graph.ChannelModels {
			channelModelByID[channelModel.ID] = channelModel
		}
		cached := CachedLogicalModel{Model: item, Revision: *graph.Revision, ProductSpec: productSpec, Defaults: map[string]any{}}
		for _, route := range graph.Routes {
			channelModel, ok := channelModelByID[route.ChannelModelID]
			if !ok || !channelModel.Enabled || !enabledSystemChannels[channelModel.ChannelID] {
				continue
			}
			if !LogicalModelRouteBillingReady(item, channelModel) {
				continue
			}
			capabilitySpec, specErr := ChannelModelCapabilitySpecForPolicy(channelModel, item.PricePolicy)
			if specErr != nil {
				continue
			}
			activeKeys := append([]string(nil), activeKeyIDsByChannel[channelModel.ChannelID]...)
			cached.Routes = append(cached.Routes, CachedLogicalRoute{
				Route:            route,
				CapabilitySpec:   capabilitySpec,
				ChannelModel:     channelModel,
				VideoDraft:       RouteVideoDraft(channelModel),
				WorkflowContract: ExtractRouteWorkflowContract(channelModel),
				ActiveKeyIDs:     activeKeys,
				AllKeysExhausted: configuredKeysByChannel[channelModel.ChannelID] && len(activeKeys) == 0,
			})
		}
		productSpec = CapabilitySpecWithRoutePresets(productSpec, enabledLogicalRouteSpecs(cached.Routes))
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

func WeightedLogicalRoute(routes []CachedLogicalRoute) CachedLogicalRoute {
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
