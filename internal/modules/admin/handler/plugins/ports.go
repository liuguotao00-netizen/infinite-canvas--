package plugins

import (
	context "context"
	adminapp "mfncanvas/internal/modules/admin/application"
	adminsvc "mfncanvas/internal/modules/admin/service"
	channelssvc "mfncanvas/internal/modules/channels/service"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	UserFromContext      func(ctx context.Context) (AuthUser, bool)
	PluginRoutesUseCases PluginRoutesUseCases
	PluginsUseCases      PluginsUseCases
}

type PluginRoutesUseCases struct {
	RequirePluginForUser               func(userID string, pluginID string) error
	RequirePluginCenterAccess          func(actor userprincipal.Actor) error
	PluginStatesForUser                func(actor userprincipal.Actor) (map[string]adminsvc.PluginStateView, error)
	WorkflowPluginStatusesForUser      func(userID string) (map[string]string, error)
	PluginsForUser                     func(actor userprincipal.Actor) ([]adminapp.AdminPluginListItem, error)
	PluginProviderCatalog              func(scope string, capability string, includeUnavailable bool) []adminapp.PluginProviderCatalogItem
	InstallPluginForAdmin              func(actor userprincipal.Actor, data []byte, fileName string) (adminapp.AdminPluginListItem, error)
	PluginPackage                      func(id string) ([]byte, string, error)
	AdminSetPluginPlatformAvailability func(actor userprincipal.Actor, pluginID string, available bool) (adminsvc.AdminPluginStateView, error)
	SetUserPluginEnabled               func(actor userprincipal.Actor, pluginID string, enabled bool) (adminsvc.PluginStateView, error)
	UninstallPluginForAdmin            func(actor userprincipal.Actor, id string) error
	AdminRequestProtocols              func(actor userprincipal.Actor) ([]channelssvc.RequestProtocolView, error)
	AdminCheckRequestProtocol          func(ctx context.Context, actor userprincipal.Actor, check channelssvc.RequestProtocolCheck) (*channelssvc.RequestProtocolCheckResult, error)
	AdminPublishRequestProtocol        func(ctx context.Context, actor userprincipal.Actor, request channelssvc.PublishRequestProtocolRequest) (*channelssvc.RequestProtocolView, error)
}

type PluginsUseCases struct {
	AdminListPlugins                   func() (adminapp.AdminPluginListView, error)
	AdminSetPluginPlatformAvailability func(actor userprincipal.Actor, pluginID string, available bool) (adminsvc.AdminPluginStateView, error)
}
