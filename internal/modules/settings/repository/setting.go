package repository

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsmodel "mfncanvas/internal/modules/settings/model"
	"mfncanvas/internal/platform/database"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GetSettings 返回 public 和 private 两行配置。
// JSON 解析错误严格向上返回，不把损坏配置静默当作零值。
func GetSettings(db *gorm.DB) (settingsdto.Settings, error) {
	return loadSettings(db, false)
}

// GetSettingsLocked 在事务内先获取事务级咨询锁再以 FOR UPDATE 锁定 public/private 两行配置，
// 即使空库尚未存在配置行也能保证并发分区保存严格串行、绝不互相覆盖。
func GetSettingsLocked(db *gorm.DB) (settingsdto.Settings, error) {
	if err := database.AdvisoryXactLock(db, "settings", "public-private"); err != nil {
		return settingsdto.Settings{}, err
	}
	return loadSettings(db, true)
}

func loadSettings(db *gorm.DB, lock bool) (settingsdto.Settings, error) {
	var items []settingsmodel.Setting
	query := db
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := query.Where("key IN ?", []string{string(settingsdto.SettingKeyPublic), string(settingsdto.SettingKeyPrivate)}).
		Find(&items).Error; err != nil {
		return settingsdto.Settings{}, err
	}
	result := settingsdto.Settings{}
	for _, item := range items {
		switch item.Key {
		case settingsdto.SettingKeyPrivate:
			if len(bytes.TrimSpace(item.Value)) == 0 {
				return settingsdto.Settings{}, fmt.Errorf("解析设置 %s 失败: 配置为空", item.Key)
			}
			if err := json.Unmarshal(item.Value, &result.Private); err != nil {
				return settingsdto.Settings{}, fmt.Errorf("解析设置 %s 失败: %w", item.Key, err)
			}
		case settingsdto.SettingKeyPublic:
			if len(bytes.TrimSpace(item.Value)) == 0 {
				return settingsdto.Settings{}, fmt.Errorf("解析设置 %s 失败: 配置为空", item.Key)
			}
			if err := json.Unmarshal(item.Value, &result.Public); err != nil {
				return settingsdto.Settings{}, fmt.Errorf("解析设置 %s 失败: %w", item.Key, err)
			}
		}
	}
	return result, nil
}

// SaveSettings 保存 public 和 private 两行配置。
func SaveSettings(db *gorm.DB, settings settingsdto.Settings, now string) (settingsdto.Settings, error) {
	persistPrivate := settings.Private
	persistPublic := settings.Public
	persistPublic.Features = settingsdto.PublicFeatureAvailability{}
	publicValue, err := json.Marshal(persistPublic)
	if err != nil {
		return settings, fmt.Errorf("序列化公开设置失败: %w", err)
	}
	privateValue, err := json.Marshal(persistPrivate)
	if err != nil {
		return settings, fmt.Errorf("序列化私有设置失败: %w", err)
	}
	items := []settingsmodel.Setting{
		{Key: settingsdto.SettingKeyPublic, Value: publicValue, CreatedAt: now, UpdatedAt: now},
		{Key: settingsdto.SettingKeyPrivate, Value: privateValue, CreatedAt: now, UpdatedAt: now},
	}
	err = db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&items).Error
	return settings, err
}

// GetSettingByKey 按 key 读取 settings 域设置行（public/private 之外的 settings 域键）。
func (store *Store) GetSettingByKey(key string) (json.RawMessage, bool, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, false, nil
	}
	db := store.db
	var err error
	var item settingsmodel.Setting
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
func (store *Store) SaveSettingByKey(key string, value json.RawMessage, updatedAt string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("设置键不能为空")
	}
	db := store.db
	item := settingsmodel.Setting{Key: settingsdto.SettingKey(key), Value: append(json.RawMessage(nil), value...), CreatedAt: updatedAt, UpdatedAt: updatedAt}
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&item).Error
}

// EnsureSettingByKey 在事务内插入缺省设置行；已存在时不覆盖。
func (store *Store) EnsureSettingByKey(key string, value json.RawMessage, now string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("设置键不能为空")
	}
	item := settingsmodel.Setting{Key: settingsdto.SettingKey(key), Value: append(json.RawMessage(nil), value...), CreatedAt: now, UpdatedAt: now}
	return store.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoNothing: true,
	}).Create(&item).Error
}

// GetSettingByKeyForUpdate 在事务内以 FOR UPDATE 锁定并读取设置行。
func (store *Store) GetSettingByKeyForUpdate(key string) (json.RawMessage, bool, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, false, nil
	}
	var item settingsmodel.Setting
	err := store.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("key = ?", key).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return append(json.RawMessage(nil), item.Value...), true, nil
}
