package bootstrap

import (
	userssvc "mfncanvas/internal/modules/users/service"

	context "context"

	adminhandlerplugins "mfncanvas/internal/modules/admin/handler/plugins"

	adminsvc "mfncanvas/internal/modules/admin/service"

	channelsapp "mfncanvas/internal/modules/channels/application"
	channelssvc "mfncanvas/internal/modules/channels/service"

	adminapp "mfncanvas/internal/modules/admin/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	workflowsapp "mfncanvas/internal/modules/workflows/application"
)

func bindPluginsHTTP(pluginsApp adminapp.Plugins, channelsApp channelsapp.Service, workflowsApp workflowsapp.Service) adminhandlerplugins.Endpoints {
	return adminhandlerplugins.Endpoints{
		UserFromContext: func(ctx context.Context) (adminhandlerplugins.AuthUser, bool) {
			result0, result1 := userssvc.UserFromContext(ctx)
			return result0, result1
		},
		PluginRoutesUseCases: adminhandlerplugins.PluginRoutesUseCases{
			RequirePluginForUser: pluginsApp.RequirePluginForUser,
			RequirePluginCenterAccess: func(actor adminhandlerplugins.AuthUser) error {
				result0 := pluginsApp.RequirePluginCenterAccess(toPluginsActor(actor))
				return result0
			},
			PluginStatesForUser: func(actor adminhandlerplugins.AuthUser) (map[string]adminsvc.PluginStateView, error) {
				result0, result1 := pluginsApp.PluginStatesForUser(toPluginsActor(actor))
				return result0, result1
			},
			WorkflowPluginStatusesForUser: workflowsApp.WorkflowPluginStatusesForUser,
			PluginsForUser: func(actor adminhandlerplugins.AuthUser) ([]adminhandlerplugins.AdminPluginListItem, error) {
				result0, result1 := pluginsApp.PluginsForUser(toPluginsActor(actor))
				return projectSlice(result0, func(value adminapp.AdminPluginListItem) adminhandlerplugins.AdminPluginListItem {
					return adminhandlerplugins.AdminPluginListItem(value)
				}), result1
			},
			PluginProviderCatalog: func(scope string, capability string, includeUnavailable bool) []adminhandlerplugins.PluginProviderCatalogItem {
				result0 := pluginsApp.PluginProviderCatalog(scope, capability, includeUnavailable)
				return projectSlice(result0, func(value adminapp.PluginProviderCatalogItem) adminhandlerplugins.PluginProviderCatalogItem {
					return toPluginsPluginProviderCatalogItem(value)
				})
			},
			InstallPluginForAdmin: func(actor adminhandlerplugins.AuthUser, data []byte, fileName string) (adminhandlerplugins.AdminPluginListItem, error) {
				result0, result1 := pluginsApp.InstallPluginForAdmin(toPluginsActor(actor), data, fileName)
				return adminhandlerplugins.AdminPluginListItem(result0), result1
			},
			PluginPackage: pluginsApp.PluginPackage,
			AdminSetPluginPlatformAvailability: func(actor adminhandlerplugins.AuthUser, pluginID string, available bool) (adminsvc.AdminPluginStateView, error) {
				result0, result1 := pluginsApp.AdminSetPluginPlatformAvailability(toPluginsActor(actor), pluginID, available)
				return result0, result1
			},
			SetUserPluginEnabled: func(actor adminhandlerplugins.AuthUser, pluginID string, enabled bool) (adminsvc.PluginStateView, error) {
				result0, result1 := pluginsApp.SetUserPluginEnabled(toPluginsActor(actor), pluginID, enabled)
				return result0, result1
			},
			UninstallPluginForAdmin: func(actor adminhandlerplugins.AuthUser, id string) error {
				result0 := pluginsApp.UninstallPluginForAdmin(toPluginsActor(actor), id)
				return result0
			},
			AdminRequestProtocols: func(actor adminhandlerplugins.AuthUser) ([]channelssvc.RequestProtocolView, error) {
				result0, result1 := channelsApp.AdminRequestProtocols(channelsActorFromPlugins(actor))
				return result0, result1
			},
			AdminCheckRequestProtocol: func(ctx context.Context, actor adminhandlerplugins.AuthUser, check channelssvc.RequestProtocolCheck) (*channelssvc.RequestProtocolCheckResult, error) {
				result0, result1 := channelsApp.AdminCheckRequestProtocol(ctx, channelsActorFromPlugins(actor), check)
				return result0, result1
			},
			AdminPublishRequestProtocol: func(ctx context.Context, actor adminhandlerplugins.AuthUser, request channelssvc.PublishRequestProtocolRequest) (*channelssvc.RequestProtocolView, error) {
				result0, result1 := channelsApp.AdminPublishRequestProtocol(ctx, channelsActorFromPlugins(actor), request)
				return result0, result1
			},
		},
		PluginsUseCases: adminhandlerplugins.PluginsUseCases{
			AdminListPlugins: func() (adminhandlerplugins.AdminPluginListView, error) {
				result0, result1 := pluginsApp.AdminListPlugins()
				return toPluginsAdminPluginListView(result0), result1
			},
			AdminSetPluginPlatformAvailability: func(actor adminhandlerplugins.AuthUser, pluginID string, available bool) (adminsvc.AdminPluginStateView, error) {
				result0, result1 := pluginsApp.AdminSetPluginPlatformAvailability(toPluginsActor(actor), pluginID, available)
				return result0, result1
			},
		},
	}
}

func channelsActorFromPlugins(actor adminhandlerplugins.AuthUser) channelsapp.Actor {
	return channelsapp.Actor{ID: actor.ID, Username: actor.Username, Role: string(actor.Role)}
}

func toPluginsActor(v adminhandlerplugins.AuthUser) usersdto.Actor {
	return usersdto.Actor{ID: v.ID, Role: string(v.Role)}
}

func toPluginsPluginProviderCatalogItem(v adminapp.PluginProviderCatalogItem) adminhandlerplugins.PluginProviderCatalogItem {
	return adminhandlerplugins.PluginProviderCatalogItem{
		ID:                v.ID,
		Version:           v.Version,
		Name:              v.Name,
		Vendor:            v.Vendor,
		Categories:        v.Categories,
		Scopes:            v.Scopes,
		Create:            v.Create,
		Poll:              v.Poll,
		ContentType:       v.ContentType,
		BaseURL:           v.BaseURL,
		Enabled:           v.Enabled,
		UnavailableReason: v.UnavailableReason,
		Parameters:        v.Parameters,
		ImageParameters:   v.ImageParameters,
		TextWire:          v.TextWire,
		Releases: func() []adminhandlerplugins.ProviderReleaseOption {
			if v.Releases == nil {
				return nil
			}
			out := make([]adminhandlerplugins.ProviderReleaseOption, len(v.Releases))
			for i, item := range v.Releases {
				out[i] = adminhandlerplugins.ProviderReleaseOption(item)
			}
			return out
		}(),
		VideoModes:   v.VideoModes,
		VideoOutputs: v.VideoOutputs,
	}
}

func toPluginsAdminPluginListView(v adminapp.AdminPluginListView) adminhandlerplugins.AdminPluginListView {
	return adminhandlerplugins.AdminPluginListView{
		Plugins: projectSlice(v.Plugins, func(value adminapp.AdminPluginListItem) adminhandlerplugins.AdminPluginListItem {
			return adminhandlerplugins.AdminPluginListItem(value)
		}),
		States: v.States,
	}
}
