package configuration

import (
	"net/http"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/platform/httpx"
)

// actorID 返回当前管理员 ID；为空时由应用层按 403 拒绝写操作（严禁跳过管理员审计）。
func (endpoints Endpoints) actorID(r *http.Request) string {
	if endpoints.ActorID == nil {
		return ""
	}
	actorID, _ := endpoints.ActorID(r.Context())
	return actorID
}

// Settings 返回前台可读的公开配置。
func (endpoints Endpoints) Settings(w http.ResponseWriter, r *http.Request) {
	settings, err := endpoints.SettingsUseCases.PublicSettings()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, settings)
}

// AdminPublicSettings 返回管理端公开配置子域视图（GET /api/admin/settings/public）。
func (endpoints Endpoints) AdminPublicSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := endpoints.SettingsUseCases.AdminPublicSettings()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, settings)
}

// AdminBasicSettings 返回管理端基础设置子域脱敏视图（GET /api/admin/settings/basic）。
func (endpoints Endpoints) AdminBasicSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := endpoints.SettingsUseCases.AdminBasicSettings()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, settings)
}

// AdminPaymentSettings 返回管理端支付设置子域视图（GET /api/admin/settings/payment）。
func (endpoints Endpoints) AdminPaymentSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := endpoints.SettingsUseCases.AdminPaymentSettings()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, settings)
}

// AdminSmsSettings 返回管理端短信登录设置子域脱敏视图（GET /api/admin/settings/sms）。
func (endpoints Endpoints) AdminSmsSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := endpoints.SettingsUseCases.AdminSmsSettings()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, settings)
}

// AdminSiteSettings 返回站点公开配置（首页横幅等）。
func (endpoints Endpoints) AdminSiteSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := endpoints.SettingsUseCases.AdminSiteSettings()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, settings)
}

// AdminSaveSiteSettings 保存站点公开配置并写审计。
func (endpoints Endpoints) AdminSaveSiteSettings(w http.ResponseWriter, r *http.Request) {
	var settings settingsdto.PublicSiteSetting
	if err := httpx.DecodeJSON(w, r, &settings); err != nil {
		return
	}
	result, err := endpoints.SettingsUseCases.SaveAdminSiteSettings(endpoints.actorID(r), settings)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSavePublicSettings 保存公开设置并写审计。
func (endpoints Endpoints) AdminSavePublicSettings(w http.ResponseWriter, r *http.Request) {
	var settings settingsdto.AdminPublicSettingsPayload
	if err := httpx.DecodeJSON(w, r, &settings); err != nil {
		return
	}
	result, err := endpoints.SettingsUseCases.SaveAdminPublicSettings(endpoints.actorID(r), settings)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSavePaymentSettings 保存支付设置并返回脱敏后的本域最小 DTO。
func (endpoints Endpoints) AdminSavePaymentSettings(w http.ResponseWriter, r *http.Request) {
	var input settingsdto.PrivatePaymentSetting
	if err := httpx.DecodeJSON(w, r, &input); err != nil {
		return
	}
	result, err := endpoints.SettingsUseCases.SaveAdminPaymentSettings(endpoints.actorID(r), input)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSaveSmsSettings 保存短信认证配置并返回脱敏后的本域最小 DTO。
func (endpoints Endpoints) AdminSaveSmsSettings(w http.ResponseWriter, r *http.Request) {
	var input settingsdto.AdminSmsSettingsPayload
	if err := httpx.DecodeJSON(w, r, &input); err != nil {
		return
	}
	result, err := endpoints.SettingsUseCases.SaveAdminSmsSettings(endpoints.actorID(r), input)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSaveBasicSettings 保存基础设置并返回规范化后的本域最小 DTO。
func (endpoints Endpoints) AdminSaveBasicSettings(w http.ResponseWriter, r *http.Request) {
	var input settingsdto.AdminBasicSettingsPayload
	if err := httpx.DecodeJSON(w, r, &input); err != nil {
		return
	}
	result, err := endpoints.SettingsUseCases.SaveAdminBasicSettings(endpoints.actorID(r), input)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminRuntimePolicy 读取运行时策略配置。
func (endpoints Endpoints) AdminRuntimePolicy(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.SettingsUseCases.RuntimePolicy()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSaveRuntimePolicy 保存运行时策略并写审计。
func (endpoints Endpoints) AdminSaveRuntimePolicy(w http.ResponseWriter, r *http.Request) {
	var input settingsdto.RuntimePolicySetting
	if err := httpx.DecodeJSON(w, r, &input); err != nil {
		return
	}
	result, err := endpoints.SettingsUseCases.SaveAdminRuntimePolicy(endpoints.actorID(r), input)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminResetRuntimePolicy 重置运行时策略为默认值并写审计。
func (endpoints Endpoints) AdminResetRuntimePolicy(w http.ResponseWriter, r *http.Request) {
	result, err := endpoints.SettingsUseCases.ResetAdminRuntimePolicy(endpoints.actorID(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}
