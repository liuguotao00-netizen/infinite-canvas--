package repository

import (
	settingsdto "mfncanvas/internal/modules/settings/dto"

	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func EditBridgeConfig(tx *gorm.DB, ownerID, id string, edit func([]byte, string, string) (json.RawMessage, bool, error)) error {
	var setting settingsdto.Setting
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(map[string]any{"key": settingsdto.SettingKeyPrivate}).First(&setting).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if err == nil {
		value, changed, err := edit(setting.Value, "channels", id)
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
