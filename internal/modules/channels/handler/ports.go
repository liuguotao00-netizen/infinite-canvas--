package channels

import (
	context "context"
	channelssvc "mfncanvas/internal/modules/channels/service"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	UserFromContext       func(ctx context.Context) (AuthUser, bool)
	VideoModelPresets     func() []channelssvc.OfficialVideoPresetEntry
	ChannelModelsUseCases ChannelModelsUseCases
	LogicalModelsUseCases LogicalModelsUseCases
	ModelCatalogUseCases  ModelCatalogUseCases
}

type ChannelModelsUseCases struct {
	FeatureEnabled           func(name string) (bool, error)
	FetchChannelModelCatalog func(request channelssvc.ChannelModelsRequest) ([]channelssvc.ChannelModelCatalogItem, error)
}

type LogicalModelsUseCases struct {
	PublicLogicalModelsForUser func(actor AuthUser, intent *channelssvc.ModelRequestIntent) ([]channelssvc.PublicLogicalModel, error)
	QuoteLogicalModel          func(userID string, logicalModelID string, intent channelssvc.ModelRequestIntent) (*channelssvc.ModelQuote, error)
	AdminLogicalModels         func(actor AuthUser) ([]channelssvc.AdminLogicalModel, error)
	SaveAdminLogicalModel      func(actor AuthUser, id string, req channelssvc.LogicalModelRequest) (*channelssvc.AdminLogicalModel, error)
	DeleteAdminLogicalModel    func(actor AuthUser, id string) error
	SimulateLogicalModelRoute  func(actor AuthUser, id string, intent channelssvc.ModelRequestIntent) (*channelssvc.RouteSimulationResult, error)
}

type ModelCatalogUseCases struct {
	ModelCatalogForUser func(actor AuthUser, intent *channelssvc.ModelCatalogIntent) (*channelssvc.ModelCatalogResponse, error)
	QuoteChannelModel   func(userID string, req channelssvc.ChannelModelQuoteRequest) (*channelssvc.ModelQuote, error)
}
