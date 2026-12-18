package repository

import (
	"encoding/json"
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"mfncanvas/internal/model"
)

// GetSettings 返回 public 和 private 两行配置（Channels 不从 settings JSON 读取）。
func GetSettings() (model.Settings, error) {
	return GetSettingsTx(nil)
}

func GetSettingsTx(tx *gorm.DB) (model.Settings, error) {
	db, err := queryDB(tx)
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
			result.Private.Storage.Providers = decryptStoredStorageProviders(result.Private.Storage.Providers)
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

// GetSettingByKey 读取任意设置行。public/private 之外的键（如 channel_media_transport）走这里。
func GetSettingByKey(key string) (json.RawMessage, bool, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, false, nil
	}
	db, err := DB()
	if err != nil {
		return nil, false, err
	}
	var item model.Setting
	err = db.Where("key = ?", key).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return append(json.RawMessage(nil), item.Value...), true, nil
}

// SaveSettingByKey 按主键写入一条设置，不改动 public/private。
func SaveSettingByKey(key string, value json.RawMessage, updatedAt string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("设置键不能为空")
	}
	db, err := DB()
	if err != nil {
		return err
	}
	item := model.Setting{Key: model.SettingKey(key), Value: append(json.RawMessage(nil), value...), CreatedAt: updatedAt, UpdatedAt: updatedAt}
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&item).Error
}

// DeleteSettingByKey removes a single settings row by key.
func DeleteSettingByKey(key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("设置键不能为空")
	}
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Where("key = ?", key).Delete(&model.Setting{}).Error
}
