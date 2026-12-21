package bootstrap

import (
	"context"

	adminhandlerconfiguration "mfncanvas/internal/modules/admin/handler/configuration"
	settingsapp "mfncanvas/internal/modules/settings/application"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	storagedto "mfncanvas/internal/modules/storage/dto"
	userssvc "mfncanvas/internal/modules/users/service"
)

// storageSettingsViewSource 是 storage 模块暴露给管理端配置聚合的只读视图能力。
type storageSettingsViewSource interface {
	AdminStorageSettingsView() (storagedto.AdminPrivateStorageSettingView, error)
}

func adminSettingsViewFromApp(result settingsapp.AdminSettingsView) adminhandlerconfiguration.AdminSettingsView {
	return adminhandlerconfiguration.AdminSettingsView{
		Public: settingsdto.PublicSetting{
			ModelChannel: result.Public.ModelChannel,
			Auth:         result.Public.Auth,
			Site:         result.Public.Site,
			Features:     result.Public.Features,
		},
		Private: adminhandlerconfiguration.AdminPrivateSettingsView{
			Channels: result.Private.Channels,
			APILog:   result.Private.APILog,
			Auth:     result.Private.Auth,
			Runtime:  result.Private.Runtime,
			Payment:  result.Private.Payment,
		},
	}
}

func adminSettingsViewWithStorage(result settingsapp.AdminSettingsView, storageView storagedto.AdminPrivateStorageSettingView) adminhandlerconfiguration.AdminSettingsView {
	view := adminSettingsViewFromApp(result)
	view.Private.Storage = storageView
	return view
}

func bindConfigurationHTTP(settingsApp settingsapp.Service, storageSettings storageSettingsViewSource) adminhandlerconfiguration.Endpoints {
	withStorage := func(result settingsapp.AdminSettingsView, err error) (adminhandlerconfiguration.AdminSettingsView, error) {
		if err != nil {
			return adminhandlerconfiguration.AdminSettingsView{}, err
		}
		var storageView storagedto.AdminPrivateStorageSettingView
		if storageSettings != nil {
			loaded, storageErr := storageSettings.AdminStorageSettingsView()
			if storageErr != nil {
				return adminhandlerconfiguration.AdminSettingsView{}, storageErr
			}
			storageView = loaded
		}
		return adminSettingsViewWithStorage(result, storageView), nil
	}
	return adminhandlerconfiguration.Endpoints{
		ActorID: func(ctx context.Context) (string, bool) {
			actor, ok := userssvc.UserFromContext(ctx)
			return actor.ID, ok
		},
		SettingsUseCases: adminhandlerconfiguration.SettingsUseCases{
			PublicSettings: settingsApp.PublicSettings,
			AdminSettings: func() (adminhandlerconfiguration.AdminSettingsView, error) {
				result, err := settingsApp.AdminSettings()
				return withStorage(result, err)
			},
			AdminSiteSettings: settingsApp.AdminSiteSettings,
			SaveAdminSiteSettings: func(actorID string, site settingsdto.PublicSiteSetting) (settingsdto.PublicSiteSetting, error) {
				return settingsApp.SaveAdminSiteSettings(site, actorID)
			},
			SaveAdminPublicSettings: func(actorID string, public settingsdto.PublicSetting) (settingsdto.PublicSetting, error) {
				return settingsApp.SaveAdminPublicSettings(public, actorID)
			},
			SaveAdminPaymentSettings: func(actorID string, input adminhandlerconfiguration.AdminPaymentSettingsInput) (adminhandlerconfiguration.AdminSettingsView, error) {
				result, err := settingsApp.SaveAdminPaymentSettings(settingsapp.AdminPaymentSettingsInput{
					Private: settingsapp.AdminPaymentPrivateSettingsInput{Payment: input.Private.Payment},
				}, actorID)
				return withStorage(result, err)
			},
			SaveAdminSmsSettings: func(actorID string, enabled bool, sms settingsdto.SmsAuthSetting) (adminhandlerconfiguration.AdminSettingsView, error) {
				result, err := settingsApp.SaveAdminSmsSettings(enabled, sms, actorID)
				return withStorage(result, err)
			},
			SaveAdminBasicSettings: func(actorID string, input adminhandlerconfiguration.AdminBasicSettingsInput) (adminhandlerconfiguration.AdminSettingsView, error) {
				result, err := settingsApp.SaveAdminBasicSettings(settingsapp.AdminBasicSettingsInput{
					Public:  settingsapp.AdminBasicPublicSettingsInput{Auth: input.Public.Auth},
					Private: settingsapp.AdminBasicPrivateSettingsInput{APILog: input.Private.APILog},
				}, actorID)
				return withStorage(result, err)
			},
			RuntimePolicy: settingsApp.RuntimePolicy,
			SaveAdminRuntimePolicy: func(actorID string, input settingsdto.RuntimePolicySetting) (settingsdto.RuntimePolicySetting, error) {
				return settingsApp.SaveAdminRuntimePolicy(input, actorID)
			},
			ResetAdminRuntimePolicy: func(actorID string) (settingsdto.RuntimePolicySetting, error) {
				return settingsApp.ResetAdminRuntimePolicy(actorID)
			},
			SaveAdminChannelSettings: func(actorID string, input adminhandlerconfiguration.AdminChannelSettingsInput) (adminhandlerconfiguration.AdminSettingsView, error) {
				result, err := settingsApp.SaveAdminChannelSettings(settingsapp.AdminChannelSettingsInput{
					Private: settingsapp.AdminChannelPrivateSettingsInput{Channels: input.Private.Channels},
				}, actorID)
				return withStorage(result, err)
			},
		},
	}
}
