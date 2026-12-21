package configuration

import (
	"context"

	settingsdto "mfncanvas/internal/modules/settings/dto"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	SettingsUseCases SettingsUseCases
	// ActorID 读取当前管理员操作者 ID；设置保存需在同一事务写审计。
	ActorID func(ctx context.Context) (string, bool)
}

type SettingsUseCases struct {
	PublicSettings           func() (settingsdto.PublicSetting, error)
	AdminSettings            func() (AdminSettingsView, error)
	AdminSiteSettings        func() (settingsdto.PublicSiteSetting, error)
	SaveAdminSiteSettings    func(actorID string, site settingsdto.PublicSiteSetting) (settingsdto.PublicSiteSetting, error)
	SaveAdminPublicSettings  func(actorID string, public settingsdto.PublicSetting) (settingsdto.PublicSetting, error)
	SaveAdminPaymentSettings func(actorID string, input AdminPaymentSettingsInput) (AdminSettingsView, error)
	SaveAdminSmsSettings     func(actorID string, enabled bool, sms settingsdto.SmsAuthSetting) (AdminSettingsView, error)
	SaveAdminBasicSettings   func(actorID string, input AdminBasicSettingsInput) (AdminSettingsView, error)
	RuntimePolicy            func() (settingsdto.RuntimePolicySetting, error)
	SaveAdminRuntimePolicy   func(actorID string, input settingsdto.RuntimePolicySetting) (settingsdto.RuntimePolicySetting, error)
	ResetAdminRuntimePolicy  func(actorID string) (settingsdto.RuntimePolicySetting, error)
	SaveAdminChannelSettings func(actorID string, input AdminChannelSettingsInput) (AdminSettingsView, error)
}
