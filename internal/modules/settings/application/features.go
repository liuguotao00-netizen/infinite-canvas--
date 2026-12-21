package application

import (
	"gorm.io/gorm"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsservice "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
)

func requireAdmin(actor Actor) error {
	if actor.Role != "admin" {
		return kernel.Forbidden("权限不足")
	}
	return nil
}

// FeatureEnabled 按功能名查询开关（短名或 JSON 字段名）。
func (svc Service) FeatureEnabled(name string) (bool, error) {
	value, err := settingsservice.GetFeatureAvailability(svc.store)
	if err != nil {
		return false, err
	}
	return value.Enabled(name)
}

// AdminFeatureAvailability 管理员读取功能开关。
func (svc Service) AdminFeatureAvailability(actor Actor) (settingsservice.FeatureAvailability, error) {
	if err := requireAdmin(actor); err != nil {
		return settingsservice.FeatureAvailability{}, err
	}
	return settingsservice.GetFeatureAvailability(svc.store)
}

// UpdateFeatureAvailability 管理员更新功能开关并记录管理端审计。
func (svc Service) UpdateFeatureAvailability(actor Actor, value settingsservice.FeatureAvailability) (settingsservice.FeatureAvailability, error) {
	if err := requireAdmin(actor); err != nil {
		return settingsservice.FeatureAvailability{}, err
	}
	var before settingsservice.FeatureAvailability
	err := svc.store.Transaction(func(tx *gorm.DB) error {
		loaded, err := settingsservice.GetFeatureAvailability(tx)
		if err != nil {
			return err
		}
		before = loaded
		if err := settingsservice.SaveFeatureAvailability(tx, value); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "feature_availability.update", "system_setting", string(settingsdto.SettingKeyFeatureAvailability), "更新功能开放配置", map[string]any{
			"before": before, "after": value,
		})
	})
	if err != nil {
		return settingsservice.FeatureAvailability{}, err
	}
	return value, nil
}
