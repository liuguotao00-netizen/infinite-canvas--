package bootstrap

import (
	"context"

	"gorm.io/gorm"

	channelsapp "mfncanvas/internal/modules/channels/application"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelshandler "mfncanvas/internal/modules/channels/handler"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsapp "mfncanvas/internal/modules/settings/application"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/shared/userprincipal"
)

func bindChannelsHTTP(channelsApp channelsapp.Service, settingsApp settingsapp.Service, activeLogicalModelTasks func(*gorm.DB, string) (int64, error), presets *channelssvc.PresetCatalog, probeChannelModel channelsapp.ChannelModelProbeFunc) channelshandler.Endpoints {
	endpoints := channelshandler.Endpoints{
		UserFromContext: userssvc.UserFromContext,
		ChannelModelsUseCases: channelshandler.ChannelModelsUseCases{
			FeatureEnabled:           settingsApp.FeatureEnabled,
			FetchChannelModelCatalog: channelsApp.FetchChannelModelCatalog,
		},
		LogicalModelsUseCases: channelshandler.LogicalModelsUseCases{
			PublicLogicalModelsForUser: func(ctx context.Context, actor userprincipal.Actor, intent *channelssvc.ModelRequestIntent) ([]channelssvc.PublicLogicalModel, error) {
				return channelsApp.WithContext(ctx).PublicLogicalModelsForUser(actor, intent)
			},
			QuoteLogicalModel: func(ctx context.Context, userID string, logicalModelID string, intent channelssvc.ModelRequestIntent) (*channelssvc.ModelQuote, error) {
				return channelsApp.WithContext(ctx).QuoteLogicalModel(userID, logicalModelID, intent)
			},
			AdminLogicalModels: func(ctx context.Context, actor userprincipal.Actor) ([]channelssvc.AdminLogicalModel, error) {
				return channelsApp.WithContext(ctx).AdminLogicalModels(actor)
			},
			SaveAdminLogicalModel: channelsApp.SaveAdminLogicalModel,
			DeleteAdminLogicalModel: func(actor userprincipal.Actor, id string) error {
				return channelsApp.DeleteAdminLogicalModel(actor, id, activeLogicalModelTasks)
			},
			SimulateLogicalModelRoute:     channelsApp.SimulateLogicalModelRoute,
			PreviewLogicalModelCapability: channelsApp.PreviewLogicalModelCapability,
		},
		ModelCatalogUseCases: channelshandler.ModelCatalogUseCases{
			ModelCatalogForUser: func(ctx context.Context, actor userprincipal.Actor, intent *channelssvc.ModelCatalogIntent) (*channelssvc.ModelCatalogResponse, error) {
				return channelsApp.WithContext(ctx).ModelCatalogForUser(actor, intent)
			},
			QuoteChannelModel: func(ctx context.Context, userID string, req channelssvc.ChannelModelQuoteRequest) (*channelssvc.ModelQuote, error) {
				return channelsApp.WithContext(ctx).QuoteChannelModel(userID, req)
			},
		},
		GatewayUseCases: channelshandler.GatewayUseCases{
			AdminGetRoutePolicy:         channelsApp.AdminGetRoutePolicy,
			AdminSaveRoutePolicy:        channelsApp.AdminSaveRoutePolicy,
			AdminLookupReferencePricing: channelsApp.AdminLookupReferencePricing,
			AdminGetChannelKeyPool:      channelsApp.AdminGetChannelKeyPool,
			AdminAddChannelKeys:         channelsApp.AdminAddChannelKeys,
			AdminUpdateChannelKey:       channelsApp.AdminUpdateChannelKey,
			AdminDeleteChannelKey:       channelsApp.AdminDeleteChannelKey,
			AdminRecoverChannelKeys:     channelsApp.AdminRecoverChannelKeys,
			AdminProbeChannelKeys: func(ctx context.Context, actor userprincipal.Actor, channelID string) (*channelsdto.ChannelKeyPoolResponse, error) {
				return channelsApp.AdminProbeChannelKeys(ctx, actor, channelID, probeChannelModel)
			},
			AdminRunChannelMonitor: func(ctx context.Context, actor userprincipal.Actor, mode string) (*channelsdto.ChannelMonitorRunSummary, error) {
				return channelsApp.AdminRunChannelMonitor(ctx, actor, mode, probeChannelModel)
			},
		},
	}
	if presets != nil {
		endpoints.VideoModelPresets = presets.Entries
	}
	return endpoints
}
