package application

import (
	settingsdto "mfncanvas/internal/modules/settings/dto"
)

// 管理端设置接口 DTO：与落盘聚合 model.Settings 分离，避免持久化结构调整直接变成公开接口变更。

type AdminSettingsView struct {
	Public  AdminPublicSettingsView  `json:"public"`
	Private AdminPrivateSettingsView `json:"private"`
}

type AdminPublicSettingsView struct {
	ModelChannel settingsdto.PublicModelChannelSetting `json:"modelChannel"`
	Auth         settingsdto.PublicAuthSetting         `json:"auth"`
	Site         settingsdto.PublicSiteSetting         `json:"site"`
	Features     settingsdto.PublicFeatureAvailability `json:"features"`
}

type AdminPrivateSettingsView struct {
	Channels []settingsdto.ChannelConfig       `json:"channels"`
	APILog   settingsdto.APILogSetting         `json:"apiLog"`
	Auth     settingsdto.PrivateAuthSetting    `json:"auth"`
	Runtime  settingsdto.RuntimePolicySetting  `json:"runtime"`
	Payment  settingsdto.PrivatePaymentSetting `json:"payment"`
}

type AdminBasicSettingsInput struct {
	Public  AdminBasicPublicSettingsInput  `json:"public"`
	Private AdminBasicPrivateSettingsInput `json:"private"`
}

type AdminBasicPublicSettingsInput struct {
	Auth settingsdto.PublicAuthSetting `json:"auth"`
}

type AdminBasicPrivateSettingsInput struct {
	APILog settingsdto.APILogSetting `json:"apiLog"`
}

type AdminChannelSettingsInput struct {
	Private AdminChannelPrivateSettingsInput `json:"private"`
}

type AdminChannelPrivateSettingsInput struct {
	Channels []settingsdto.ChannelConfig `json:"channels"`
}

type AdminPaymentSettingsInput struct {
	Private AdminPaymentPrivateSettingsInput `json:"private"`
}

type AdminPaymentPrivateSettingsInput struct {
	Payment settingsdto.PrivatePaymentSetting `json:"payment"`
}

func adminSettingsViewFromModel(settings settingsdto.Settings[settingsdto.ChannelConfig]) AdminSettingsView {
	return AdminSettingsView{
		Public: AdminPublicSettingsView{
			ModelChannel: settings.Public.ModelChannel,
			Auth:         settings.Public.Auth,
			Site:         settings.Public.Site,
			Features:     settings.Public.Features,
		},
		Private: AdminPrivateSettingsView{
			Channels: settings.Private.Channels,
			APILog:   settings.Private.APILog,
			Auth:     settings.Private.Auth,
			Runtime:  settings.Private.Runtime,
			Payment:  settings.Private.Payment,
		},
	}
}
