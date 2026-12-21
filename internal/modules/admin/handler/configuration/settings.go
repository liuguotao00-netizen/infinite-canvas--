package configuration

import (
	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

// actorID 返回当前管理员 ID；测试直接调用 handler 时允许为空（服务层跳过审计）。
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

// AdminSettings 返回管理端完整配置视图（凭据脱敏）。
func (endpoints Endpoints) AdminSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := endpoints.SettingsUseCases.AdminSettings()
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
	var settings settingsdto.PublicSetting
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

// AdminSavePaymentSettings 保存支付设置并写审计。
func (endpoints Endpoints) AdminSavePaymentSettings(w http.ResponseWriter, r *http.Request) {
	var input AdminPaymentSettingsInput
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

type adminSmsSettingsRequest struct {
	Enabled bool                       `json:"enabled"`
	Sms     settingsdto.SmsAuthSetting `json:"sms"`
}

// AdminSaveSmsSettings 保存短信认证配置并写审计。
func (endpoints Endpoints) AdminSaveSmsSettings(w http.ResponseWriter, r *http.Request) {
	var request adminSmsSettingsRequest
	if err := httpx.DecodeJSON(w, r, &request); err != nil {
		return
	}
	result, err := endpoints.SettingsUseCases.SaveAdminSmsSettings(endpoints.actorID(r), request.Enabled, request.Sms)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSaveBasicSettings 保存基础设置并写审计。
func (endpoints Endpoints) AdminSaveBasicSettings(w http.ResponseWriter, r *http.Request) {
	var input AdminBasicSettingsInput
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

// AdminSaveChannelSettings 保存渠道设置并写审计。
func (endpoints Endpoints) AdminSaveChannelSettings(w http.ResponseWriter, r *http.Request) {
	var input AdminChannelSettingsInput
	if err := httpx.DecodeJSON(w, r, &input); err != nil {
		return
	}
	result, err := endpoints.SettingsUseCases.SaveAdminChannelSettings(endpoints.actorID(r), input)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}
