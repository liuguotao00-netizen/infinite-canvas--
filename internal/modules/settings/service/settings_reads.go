package service

import (
	"gorm.io/gorm"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsrepository "mfncanvas/internal/modules/settings/repository"
)

// ReadRuntimePolicy 读取并归一化运行时策略（事务内也可安全调用）。
func ReadRuntimePolicy(db *gorm.DB) (settingsdto.RuntimePolicySetting, error) {
	settings, err := settingsrepository.GetSettings[settingsdto.ChannelConfig](db)
	if err != nil {
		return settingsdto.RuntimePolicySetting{}, err
	}
	return NormalizeRuntimePolicy(settings.Private.Runtime), nil
}
