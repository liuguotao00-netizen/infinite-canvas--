package service

import (
	"strings"

	"mfncanvas/model"
	"mfncanvas/repository"
)

func normalizePrivatePaymentSetting(setting model.PrivatePaymentSetting) model.PrivatePaymentSetting {
	setting.SiteOrigin = strings.TrimRight(strings.TrimSpace(setting.SiteOrigin), "/")
	setting.Membership = normalizeMembershipSalesSetting(setting.Membership)
	return setting
}

func normalizeMembershipSalesSetting(setting model.MembershipSalesSetting) model.MembershipSalesSetting {
	return setting
}

// SaveAdminPaymentSettings 只更新支付配置。
func SaveAdminPaymentSettings(input model.Settings) (model.Settings, error) {
	saved, err := repository.GetSettings()
	if err != nil {
		return model.Settings{}, err
	}
	saved = normalizeSettings(saved)
	settings := saved
	settings.Private.Payment = input.Private.Payment
	settings = normalizeSettings(settings)
	keepPrivatePaymentSecrets(&settings, saved)
	result, err := repository.SaveSettings(settings, now())
	return hidePrivateAPIKeys(result), err
}

func keepPrivatePaymentSecrets(settings *model.Settings, saved model.Settings) {
	if strings.TrimSpace(settings.Private.Payment.Alipay.PrivateKey) == "" {
		settings.Private.Payment.Alipay.PrivateKey = saved.Private.Payment.Alipay.PrivateKey
	}
}

func hidePrivatePaymentSecrets(settings model.Settings) model.Settings {
	settings.Private.Payment.Alipay.PrivateKey = ""
	return settings
}