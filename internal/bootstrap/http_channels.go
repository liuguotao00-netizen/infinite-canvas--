package bootstrap

import (
	"gorm.io/gorm"

	"context"

	channelsapp "mfncanvas/internal/modules/channels/application"
	channelshandler "mfncanvas/internal/modules/channels/handler"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsapp "mfncanvas/internal/modules/settings/application"
	userssvc "mfncanvas/internal/modules/users/service"
)

func bindChannelsHTTP(channelsApp channelsapp.Service, settingsApp settingsapp.Service, activeLogicalModelTasks func(*gorm.DB, string) (int64, error), presets *channelssvc.PresetCatalog) channelshandler.Endpoints {
	endpoints := channelshandler.Endpoints{
		UserFromContext: func(ctx context.Context) (channelshandler.AuthUser, bool) {
			result0, result1 := userssvc.UserFromContext(ctx)
			return result0, result1
		},
		ChannelModelsUseCases: channelshandler.ChannelModelsUseCases{
			FeatureEnabled:           settingsApp.FeatureEnabled,
			FetchChannelModelCatalog: channelsApp.FetchChannelModelCatalog,
		},
		LogicalModelsUseCases: channelshandler.LogicalModelsUseCases{
			PublicLogicalModelsForUser: func(actor channelshandler.AuthUser, intent *channelssvc.ModelRequestIntent) ([]channelssvc.PublicLogicalModel, error) {
				return channelsApp.PublicLogicalModelsForUser(channelsActor(actor), intent)
			},
			QuoteLogicalModel: channelsApp.QuoteLogicalModel,
			AdminLogicalModels: func(actor channelshandler.AuthUser) ([]channelssvc.AdminLogicalModel, error) {
				return channelsApp.AdminLogicalModels(channelsActor(actor))
			},
			SaveAdminLogicalModel: func(actor channelshandler.AuthUser, id string, req channelssvc.LogicalModelRequest) (*channelssvc.AdminLogicalModel, error) {
				return channelsApp.SaveAdminLogicalModel(channelsActor(actor), id, req)
			},
			DeleteAdminLogicalModel: func(actor channelshandler.AuthUser, id string) error {
				return channelsApp.DeleteAdminLogicalModel(channelsActor(actor), id, activeLogicalModelTasks)
			},
			SimulateLogicalModelRoute: func(actor channelshandler.AuthUser, id string, intent channelssvc.ModelRequestIntent) (*channelssvc.RouteSimulationResult, error) {
				return channelsApp.SimulateLogicalModelRoute(channelsActor(actor), id, intent)
			},
		},
		ModelCatalogUseCases: channelshandler.ModelCatalogUseCases{
			ModelCatalogForUser: func(actor channelshandler.AuthUser, intent *channelssvc.ModelCatalogIntent) (*channelssvc.ModelCatalogResponse, error) {
				return channelsApp.ModelCatalogForUser(channelsActor(actor), intent)
			},
			QuoteChannelModel: channelsApp.QuoteChannelModel,
		},
	}
	if presets != nil {
		endpoints.VideoModelPresets = presets.Entries
	}
	return endpoints
}

func channelsActor(user channelshandler.AuthUser) channelsapp.Actor {
	return user.Actor()
}
