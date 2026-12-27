package bootstrap

import (
	"context"

	adminhandlerconfiguration "mfncanvas/internal/modules/admin/handler/configuration"
	settingsapp "mfncanvas/internal/modules/settings/application"
	userssvc "mfncanvas/internal/modules/users/service"
)

func bindConfigurationHTTP(settingsApp settingsapp.Service) adminhandlerconfiguration.Endpoints {
	return adminhandlerconfiguration.Endpoints{
		ActorID: func(ctx context.Context) (string, bool) {
			actor, ok := userssvc.UserFromContext(ctx)
			return actor.ID, ok
		},
		SettingsUseCases: adminhandlerconfiguration.SettingsUseCases{
			PublicSettings:           settingsApp.PublicSettings,
			AdminPublicSettings:      settingsApp.AdminPublicSettings,
			AdminBasicSettings:       settingsApp.AdminBasicSettings,
			AdminPaymentSettings:     settingsApp.AdminPaymentSettings,
			AdminSmsSettings:         settingsApp.AdminSmsSettings,
			AdminSiteSettings:        settingsApp.AdminSiteSettings,
			SaveAdminSiteSettings:    settingsApp.SaveAdminSiteSettings,
			SaveAdminPublicSettings:  settingsApp.SaveAdminPublicSettings,
			SaveAdminPaymentSettings: settingsApp.SaveAdminPaymentSettings,
			SaveAdminSmsSettings:     settingsApp.SaveAdminSmsSettings,
			SaveAdminBasicSettings:   settingsApp.SaveAdminBasicSettings,
			RuntimePolicy:            settingsApp.RuntimePolicy,
			SaveAdminRuntimePolicy:   settingsApp.SaveAdminRuntimePolicy,
			ResetAdminRuntimePolicy:  settingsApp.ResetAdminRuntimePolicy,
		},
	}
}
