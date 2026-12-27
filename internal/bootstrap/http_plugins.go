package bootstrap

import (
	adminapp "mfncanvas/internal/modules/admin/application"
	adminhandlerplugins "mfncanvas/internal/modules/admin/handler/plugins"
	channelsapp "mfncanvas/internal/modules/channels/application"
	userssvc "mfncanvas/internal/modules/users/service"
	workflowsapp "mfncanvas/internal/modules/workflows/application"
)

func bindPluginsHTTP(pluginsApp adminapp.Plugins, channelsApp channelsapp.Service, workflowsApp workflowsapp.Service) adminhandlerplugins.Endpoints {
	return adminhandlerplugins.Endpoints{
		UserFromContext: userssvc.UserFromContext,
		PluginRoutesUseCases: adminhandlerplugins.PluginRoutesUseCases{
			RequirePluginForUser:               pluginsApp.RequirePluginForUser,
			RequirePluginCenterAccess:          pluginsApp.RequirePluginCenterAccess,
			PluginStatesForUser:                pluginsApp.PluginStatesForUser,
			WorkflowPluginStatusesForUser:      workflowsApp.WorkflowPluginStatusesForUser,
			PluginsForUser:                     pluginsApp.PluginsForUser,
			PluginProviderCatalog:              pluginsApp.PluginProviderCatalog,
			InstallPluginForAdmin:              pluginsApp.InstallPluginForAdmin,
			PluginPackage:                      pluginsApp.PluginPackage,
			AdminSetPluginPlatformAvailability: pluginsApp.AdminSetPluginPlatformAvailability,
			SetUserPluginEnabled:               pluginsApp.SetUserPluginEnabled,
			UninstallPluginForAdmin:            pluginsApp.UninstallPluginForAdmin,
			AdminRequestProtocols:              channelsApp.AdminRequestProtocols,
			AdminCheckRequestProtocol:          channelsApp.AdminCheckRequestProtocol,
			AdminPublishRequestProtocol:        channelsApp.AdminPublishRequestProtocol,
		},
		PluginsUseCases: adminhandlerplugins.PluginsUseCases{
			AdminListPlugins:                   pluginsApp.AdminListPlugins,
			AdminSetPluginPlatformAvailability: pluginsApp.AdminSetPluginPlatformAvailability,
		},
	}
}
