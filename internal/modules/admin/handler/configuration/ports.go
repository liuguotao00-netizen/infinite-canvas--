package configuration

import (
	"context"

	settingsdto "mfncanvas/internal/modules/settings/dto"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	SettingsUseCases SettingsUseCases
	// ActorID 读取当前管理员操作者 ID；全部设置写操作强制要求非空并在同事务写审计。
	ActorID func(ctx context.Context) (string, bool)
}

type SettingsUseCases struct {
	PublicSettings           func() (settingsdto.PublicSetting, error)
	AdminPublicSettings      func() (settingsdto.AdminPublicSettingsPayload, error)
	AdminBasicSettings       func() (settingsdto.AdminBasicSettingsPayload, error)
	AdminPaymentSettings     func() (settingsdto.PrivatePaymentSetting, error)
	AdminSmsSettings         func() (settingsdto.AdminSmsSettingsPayload, error)
	AdminSiteSettings        func() (settingsdto.PublicSiteSetting, error)
	SaveAdminSiteSettings    func(actorID string, site settingsdto.PublicSiteSetting) (settingsdto.PublicSiteSetting, error)
	SaveAdminPublicSettings  func(actorID string, public settingsdto.AdminPublicSettingsPayload) (settingsdto.AdminPublicSettingsPayload, error)
	SaveAdminPaymentSettings func(actorID string, input settingsdto.PrivatePaymentSetting) (settingsdto.PrivatePaymentSetting, error)
	SaveAdminSmsSettings     func(actorID string, input settingsdto.AdminSmsSettingsPayload) (settingsdto.AdminSmsSettingsPayload, error)
	SaveAdminBasicSettings   func(actorID string, input settingsdto.AdminBasicSettingsPayload) (settingsdto.AdminBasicSettingsPayload, error)
	RuntimePolicy            func() (settingsdto.RuntimePolicySetting, error)
	SaveAdminRuntimePolicy   func(actorID string, input settingsdto.RuntimePolicySetting) (settingsdto.RuntimePolicySetting, error)
	ResetAdminRuntimePolicy  func(actorID string) (settingsdto.RuntimePolicySetting, error)
}
