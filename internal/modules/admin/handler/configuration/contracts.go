package configuration

import (
	"encoding/json"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	storagedto "mfncanvas/internal/modules/storage/dto"
)

// HTTP 边界保留原始字段与序列化约定；设置 DTO 统一复用 settings/dto canonical 定义。
type AdminSettingsView struct {
	Public  settingsdto.PublicSetting `json:"public"`
	Private AdminPrivateSettingsView  `json:"private"`
}

type AdminPrivateSettingsView struct {
	Channels []settingsdto.ChannelConfig               `json:"channels"`
	APILog   settingsdto.APILogSetting                 `json:"apiLog"`
	Auth     settingsdto.PrivateAuthSetting            `json:"auth"`
	Storage  storagedto.AdminPrivateStorageSettingView `json:"storage"`
	Runtime  settingsdto.RuntimePolicySetting          `json:"runtime"`
	Payment  settingsdto.PrivatePaymentSetting         `json:"payment"`
}

// AdminPaymentSettingsInput 兼容管理端完整 AdminSettings 回传：只采用 private.payment，其余已知字段接受但忽略。
type AdminPaymentSettingsInput struct {
	Public  json.RawMessage                  `json:"public,omitempty"`
	Private AdminPaymentPrivateSettingsInput `json:"private"`
}

type AdminPaymentPrivateSettingsInput struct {
	Channels json.RawMessage                   `json:"channels,omitempty"`
	APILog   json.RawMessage                   `json:"apiLog,omitempty"`
	Auth     json.RawMessage                   `json:"auth,omitempty"`
	Storage  json.RawMessage                   `json:"storage,omitempty"`
	Runtime  json.RawMessage                   `json:"runtime,omitempty"`
	Payment  settingsdto.PrivatePaymentSetting `json:"payment"`
}

// AdminBasicSettingsInput 兼容管理端完整 AdminSettings 回传：只采用 public.auth 与 private.apiLog。
type AdminBasicSettingsInput struct {
	Public  AdminBasicPublicSettingsInput  `json:"public"`
	Private AdminBasicPrivateSettingsInput `json:"private"`
}

type AdminBasicPublicSettingsInput struct {
	ModelChannel json.RawMessage               `json:"modelChannel,omitempty"`
	Auth         settingsdto.PublicAuthSetting `json:"auth"`
	Site         json.RawMessage               `json:"site,omitempty"`
	Features     json.RawMessage               `json:"features,omitempty"`
}

type AdminBasicPrivateSettingsInput struct {
	Channels json.RawMessage           `json:"channels,omitempty"`
	APILog   settingsdto.APILogSetting `json:"apiLog"`
	Auth     json.RawMessage           `json:"auth,omitempty"`
	Storage  json.RawMessage           `json:"storage,omitempty"`
	Runtime  json.RawMessage           `json:"runtime,omitempty"`
	Payment  json.RawMessage           `json:"payment,omitempty"`
}

// AdminChannelSettingsInput 兼容完整 AdminSettings 回传，只采用 private.channels。
type AdminChannelSettingsInput struct {
	Public  json.RawMessage                  `json:"public,omitempty"`
	Private AdminChannelPrivateSettingsInput `json:"private"`
}

type AdminChannelPrivateSettingsInput struct {
	Channels []settingsdto.ChannelConfig `json:"channels"`
	APILog   json.RawMessage             `json:"apiLog,omitempty"`
	Auth     json.RawMessage             `json:"auth,omitempty"`
	Storage  json.RawMessage             `json:"storage,omitempty"`
	Runtime  json.RawMessage             `json:"runtime,omitempty"`
	Payment  json.RawMessage             `json:"payment,omitempty"`
}
