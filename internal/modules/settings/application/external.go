package application

import (
	"encoding/json"

	"gorm.io/gorm"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsrepository "mfncanvas/internal/modules/settings/repository"
	"mfncanvas/internal/platform/kernel"
)

// EditBridgeConfigTx 在调用方事务内加锁编辑系统私有配置中的 Bridge 引用（供 workflows 删除系统 Bridge 复用）。
func (svc Service) EditBridgeConfigTx(tx *gorm.DB, bridgeID string, edit func(raw []byte, bridgeID string) (json.RawMessage, bool, error)) error {
	return settingsrepository.EditBridgeConfig(tx, bridgeID, edit)
}

// PaymentSettings 读取归一化后的支付/销售配置。
func (svc Service) PaymentSettings() (settingsdto.PrivatePaymentSetting, error) {
	settings, err := settingsrepository.GetSettings(svc.store)
	if err != nil {
		return settingsdto.PrivatePaymentSetting{}, err
	}
	return svc.normalizePayment(settings.Private.Payment), nil
}

// UpdatePaymentSettings 在归一化读取基础上修改支付/销售配置并保存（单事务内加密存储凭据）。
func (svc Service) UpdatePaymentSettings(mutate func(*settingsdto.PrivatePaymentSetting) error) (settingsdto.PrivatePaymentSetting, error) {
	settings, err := settingsrepository.GetSettings(svc.store)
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
	if _, err := settingsrepository.SaveSettings(svc.store, settings, kernel.Now()); err != nil {
		return settingsdto.PrivatePaymentSetting{}, err
	}
	return settings.Private.Payment, nil
}
