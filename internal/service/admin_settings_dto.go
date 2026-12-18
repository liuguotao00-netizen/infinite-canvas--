package service

import "mfncanvas/internal/model"

// 管理端设置接口 DTO：与落盘聚合 model.Settings 分离，避免持久化结构调整直接变成公开接口变更。

type AdminSettingsView struct {
	Public  AdminPublicSettingsView  `json:"public"`
	Private AdminPrivateSettingsView `json:"private"`
}

type AdminPublicSettingsView struct {
	ModelChannel model.PublicModelChannelSetting `json:"modelChannel"`
	Auth         model.PublicAuthSetting         `json:"auth"`
	Storage      model.PublicStorageSetting      `json:"storage"`
	Site         model.PublicSiteSetting         `json:"site"`
	Features     model.PublicFeatureAvailability `json:"features,omitempty"`
}

type AdminPrivateSettingsView struct {
	Channels []model.ModelChannel        `json:"channels"`
	APILog   model.APILogSetting         `json:"apiLog"`
	Auth     model.PrivateAuthSetting    `json:"auth"`
	Storage  model.PrivateStorageSetting `json:"storage"`
	Runtime  model.RuntimePolicySetting  `json:"runtime"`
	Payment  model.PrivatePaymentSetting `json:"payment"`
}

type AdminSettingsInput struct {
	Public  AdminPublicSettingsView  `json:"public"`
	Private AdminPrivateSettingsView `json:"private"`
}

type AdminBasicSettingsInput struct {
	Public  AdminBasicPublicSettingsInput  `json:"public"`
	Private AdminBasicPrivateSettingsInput `json:"private"`
}

type AdminBasicPublicSettingsInput struct {
	Auth model.PublicAuthSetting `json:"auth"`
}

type AdminBasicPrivateSettingsInput struct {
	APILog model.APILogSetting `json:"apiLog"`
}

type AdminStorageSettingsInput struct {
	Private AdminStoragePrivateSettingsInput `json:"private"`
}

type AdminStoragePrivateSettingsInput struct {
	Storage model.PrivateStorageSetting `json:"storage"`
}

type AdminChannelSettingsInput struct {
	Private AdminChannelPrivateSettingsInput `json:"private"`
}

type AdminChannelPrivateSettingsInput struct {
	Channels []model.ModelChannel `json:"channels"`
}

type AdminPaymentSettingsInput struct {
	Private AdminPaymentPrivateSettingsInput `json:"private"`
}

type AdminPaymentPrivateSettingsInput struct {
	Payment model.PrivatePaymentSetting `json:"payment"`
}

func adminSettingsModelFromInput(input AdminSettingsInput) model.Settings {
	return model.Settings{
		Public: model.PublicSetting{
			ModelChannel: input.Public.ModelChannel,
			Auth:         input.Public.Auth,
			Storage:      input.Public.Storage,
			Site:         input.Public.Site,
			Features:     input.Public.Features,
		},
		Private: model.PrivateSetting{
			Channels: input.Private.Channels,
			APILog:   input.Private.APILog,
			Auth:     input.Private.Auth,
			Storage:  input.Private.Storage,
			Runtime:  input.Private.Runtime,
			Payment:  input.Private.Payment,
		},
	}
}

func adminSettingsViewFromModel(settings model.Settings) AdminSettingsView {
	return AdminSettingsView{
		Public: AdminPublicSettingsView{
			ModelChannel: settings.Public.ModelChannel,
			Auth:         settings.Public.Auth,
			Storage:      settings.Public.Storage,
			Site:         settings.Public.Site,
			Features:     settings.Public.Features,
		},
		Private: AdminPrivateSettingsView{
			Channels: settings.Private.Channels,
			APILog:   settings.Private.APILog,
			Auth:     settings.Private.Auth,
			Storage:  settings.Private.Storage,
			Runtime:  settings.Private.Runtime,
			Payment:  settings.Private.Payment,
		},
	}
}
