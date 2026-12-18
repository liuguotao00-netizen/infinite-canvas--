package service

import (
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// SettingsForSmsSend 读取完整私有配置（含密钥），仅供服务端发送与本地探活工具使用。
func SettingsForSmsSend() (model.Settings, error) {
	saved, err := repository.GetSettings()
	if err != nil {
		return model.Settings{}, err
	}
	return normalizeSettings(saved), nil
}

// SaveAdminSmsSettings 仅更新短信登录：公开开关与私有厂商/策略配置。
func SaveAdminSmsSettings(enabled bool, sms model.SmsAuthSetting) (AdminSettingsView, error) {
	saved, err := repository.GetSettings()
	if err != nil {
		return AdminSettingsView{}, err
	}
	saved = normalizeSettings(saved)
	settings := saved
	settings.Public.Auth.Sms.Enabled = enabled
	settings.Private.Auth.Sms = sms
	settings = normalizeSettings(settings)
	keepPrivateSmsSecrets(&settings, saved)
	result, err := saveSettings(settings, now())
	return adminSettingsViewFromModel(hidePrivateAPIKeys(result)), err
}
