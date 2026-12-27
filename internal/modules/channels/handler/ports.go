package channels

import (
	context "context"
	channelssvc "mfncanvas/internal/modules/channels/service"
	userprincipal "mfncanvas/internal/shared/userprincipal"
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
	PublicLogicalModelsForUser    func(ctx context.Context, actor userprincipal.Actor, intent *channelssvc.ModelRequestIntent) ([]channelssvc.PublicLogicalModel, error)
	QuoteLogicalModel             func(ctx context.Context, userID string, logicalModelID string, intent channelssvc.ModelRequestIntent) (*channelssvc.ModelQuote, error)
	AdminLogicalModels            func(ctx context.Context, actor userprincipal.Actor) ([]channelssvc.AdminLogicalModel, error)
	SaveAdminLogicalModel         func(actor userprincipal.Actor, id string, req channelssvc.LogicalModelRequest) (*channelssvc.AdminLogicalModel, error)
	DeleteAdminLogicalModel       func(actor userprincipal.Actor, id string) error
	SimulateLogicalModelRoute     func(actor userprincipal.Actor, id string, intent channelssvc.ModelRequestIntent) (*channelssvc.RouteSimulationResult, error)
	PreviewLogicalModelCapability func(actor userprincipal.Actor, req channelssvc.LogicalCapabilityPreviewRequest) (*channelssvc.LogicalCapabilityPreviewResponse, error)
}

type ModelCatalogUseCases struct {
	ModelCatalogForUser func(ctx context.Context, actor userprincipal.Actor, intent *channelssvc.ModelCatalogIntent) (*channelssvc.ModelCatalogResponse, error)
	QuoteChannelModel   func(ctx context.Context, userID string, req channelssvc.ChannelModelQuoteRequest) (*channelssvc.ModelQuote, error)
}
