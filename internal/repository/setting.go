package repository

import (
	"encoding/json"

	"gorm.io/gorm/clause"
	"mfncanvas/internal/model"
)

// GetSettings 返回 public 和 private 两行配置（Channels 不从 settings JSON 读取）。
func GetSettings() (model.Settings, error) {
	db, err := DB()
	if err != nil {
		return model.Settings{}, err
	}
	var items []model.Setting
	if err := db.Find(&items).Error; err != nil {
		return model.Settings{}, err
	}
	result := model.Settings{}
	for _, item := range items {
		if item.Key == model.SettingKeyPrivate {
			_ = json.Unmarshal(item.Value, &result.Private)
			result.Private.Channels = nil
		} else if item.Key == model.SettingKeyPublic {
			_ = json.Unmarshal(item.Value, &result.Public)
		}
	}
	return result, nil
}

// SaveSettings 保存 public 和 private 两行配置（剥离 Channels，渠道只写 model_channels）。
func SaveSettings(settings model.Settings, now string) (model.Settings, error) {
	db, err := DB()
	if err != nil {
		return settings, err
	}
	persistPrivate := settings.Private
	persistPrivate.Channels = nil
	persistPublic := settings.Public
	persistPublic.Features = model.PublicFeatureAvailability{}
	publicValue, _ := json.Marshal(persistPublic)
	privateValue, _ := json.Marshal(persistPrivate)
	items := []model.Setting{
		{Key: model.SettingKeyPublic, Value: publicValue, CreatedAt: now, UpdatedAt: now},
		{Key: model.SettingKeyPrivate, Value: privateValue, CreatedAt: now, UpdatedAt: now},
	}
	err = db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&items).Error
	return settings, err
}
