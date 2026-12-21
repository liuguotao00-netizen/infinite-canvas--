package application

import (
	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsrepository "mfncanvas/internal/modules/settings/repository"
	"mfncanvas/internal/platform/kernel"
)

// PaymentSettings 读取归一化后的支付/销售配置。
func (svc Service) PaymentSettings() (settingsdto.PrivatePaymentSetting, error) {
	settings, err := settingsrepository.GetSettings[settingsdto.ChannelConfig](svc.store)
	if err != nil {
		return settingsdto.PrivatePaymentSetting{}, err
	}
	return svc.normalizePayment(settings.Private.Payment), nil
}

// UpdatePaymentSettings 在归一化读取基础上修改支付/销售配置并保存（单事务内加密存储凭据）。
func (svc Service) UpdatePaymentSettings(mutate func(*settingsdto.PrivatePaymentSetting) error) (settingsdto.PrivatePaymentSetting, error) {
	settings, err := settingsrepository.GetSettings[settingsdto.ChannelConfig](svc.store)
	if err != nil {
		return settingsdto.PrivatePaymentSetting{}, err
	}
	settings = svc.normalizeSettings(settings)
	if mutate != nil {
		if err := mutate(&settings.Private.Payment); err != nil {
			return settingsdto.PrivatePaymentSetting{}, err
		}
	}
	settings = svc.normalizeSettings(settings)
	if _, err := svc.saveSettings(svc.store, settings, kernel.Now()); err != nil {
		return settingsdto.PrivatePaymentSetting{}, err
	}
	return settings.Private.Payment, nil
}
