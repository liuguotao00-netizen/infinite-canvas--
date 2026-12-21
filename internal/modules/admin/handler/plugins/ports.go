package plugins

import (
	context "context"
	adminsvc "mfncanvas/internal/modules/admin/service"
	channelssvc "mfncanvas/internal/modules/channels/service"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	UserFromContext      func(ctx context.Context) (AuthUser, bool)
	PluginRoutesUseCases PluginRoutesUseCases
	PluginsUseCases      PluginsUseCases
}

type PluginRoutesUseCases struct {
	RequirePluginForUser               func(userID string, pluginID string) error
	RequirePluginCenterAccess          func(actor AuthUser) error
	PluginStatesForUser                func(actor AuthUser) (map[string]adminsvc.PluginStateView, error)
	WorkflowPluginStatusesForUser      func(userID string) (map[string]string, error)
	PluginsForUser                     func(actor AuthUser) ([]AdminPluginListItem, error)
	PluginProviderCatalog              func(scope string, capability string, includeUnavailable bool) []PluginProviderCatalogItem
	InstallPluginForAdmin              func(actor AuthUser, data []byte, fileName string) (AdminPluginListItem, error)
	PluginPackage                      func(id string) ([]byte, string, error)
	AdminSetPluginPlatformAvailability func(actor AuthUser, pluginID string, available bool) (adminsvc.AdminPluginStateView, error)
	SetUserPluginEnabled               func(actor AuthUser, pluginID string, enabled bool) (adminsvc.PluginStateView, error)
	UninstallPluginForAdmin            func(actor AuthUser, id string) error
	AdminRequestProtocols              func(actor AuthUser) ([]channelssvc.RequestProtocolView, error)
	AdminCheckRequestProtocol          func(ctx context.Context, actor AuthUser, check channelssvc.RequestProtocolCheck) (*channelssvc.RequestProtocolCheckResult, error)
	AdminPublishRequestProtocol        func(ctx context.Context, actor AuthUser, request channelssvc.PublishRequestProtocolRequest) (*channelssvc.RequestProtocolView, error)
}

type PluginsUseCases struct {
	AdminListPlugins                   func() (AdminPluginListView, error)
	AdminSetPluginPlatformAvailability func(actor AuthUser, pluginID string, available bool) (adminsvc.AdminPluginStateView, error)
}
