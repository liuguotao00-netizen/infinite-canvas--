package repository

import (
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsmodel "mfncanvas/internal/modules/settings/model"
)

// EditBridgeConfig 在调用方事务内加行锁更新系统私有设置 JSON 中引用的 Bridge 配置。
func EditBridgeConfig(tx *gorm.DB, bridgeID string, edit func(raw []byte, bridgeID string) (json.RawMessage, bool, error)) error {
	if tx == nil {
		return errors.New("清理 Bridge 配置必须在事务内执行")
	}
	if edit == nil {
		return nil
	}
	var setting settingsmodel.Setting
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(map[string]any{"key": settingsdto.SettingKeyPrivate}).First(&setting).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if err == nil {
		value, changed, err := edit(setting.Value, bridgeID)
		if err != nil {
			return err
		}
		if changed {
			setting.Value, setting.UpdatedAt = value, time.Now().UTC().Format(time.RFC3339Nano)
			if err := tx.Select("Value", "UpdatedAt").Save(&setting).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
