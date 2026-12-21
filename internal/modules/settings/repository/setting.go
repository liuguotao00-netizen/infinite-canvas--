package repository

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GetSettings 返回 public 和 private 两行配置（Channels 不从 settings JSON 读取）。
// JSON 解析错误严格向上返回，不把损坏配置静默当作零值。
func GetSettings[T any](db *gorm.DB) (settingsdto.Settings[T], error) {
	return loadSettings[T](db, false)
}

// GetSettingsLocked 在事务内读取并锁定 public/private 两行配置：
// PostgreSQL 使用 FOR UPDATE，SQLite 先执行无副作用写语句取得 immediate 级写锁，防止并发保存互相覆盖。
func GetSettingsLocked[T any](db *gorm.DB) (settingsdto.Settings[T], error) {
	if db.Dialector.Name() == "sqlite" {
		if err := db.Model(&settingsdto.Setting{}).
			Where("key IN ?", []string{string(settingsdto.SettingKeyPublic), string(settingsdto.SettingKeyPrivate)}).
			UpdateColumn("updated_at", gorm.Expr("updated_at")).Error; err != nil {
			return settingsdto.Settings[T]{}, err
		}
		return loadSettings[T](db, false)
	}
	return loadSettings[T](db, true)
}

func loadSettings[T any](db *gorm.DB, lock bool) (settingsdto.Settings[T], error) {
	var items []settingsdto.Setting
	query := db
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := query.Where("key IN ?", []string{string(settingsdto.SettingKeyPublic), string(settingsdto.SettingKeyPrivate)}).
		Find(&items).Error; err != nil {
		return settingsdto.Settings[T]{}, err
	}
	result := settingsdto.Settings[T]{}
	for _, item := range items {
		switch item.Key {
		case settingsdto.SettingKeyPrivate:
			if len(bytes.TrimSpace(item.Value)) == 0 {
				return settingsdto.Settings[T]{}, fmt.Errorf("解析设置 %s 失败: 配置为空", item.Key)
			}
			if err := json.Unmarshal(item.Value, &result.Private); err != nil {
				return settingsdto.Settings[T]{}, fmt.Errorf("解析设置 %s 失败: %w", item.Key, err)
			}
			result.Private.Channels = nil
		case settingsdto.SettingKeyPublic:
			if len(bytes.TrimSpace(item.Value)) == 0 {
				return settingsdto.Settings[T]{}, fmt.Errorf("解析设置 %s 失败: 配置为空", item.Key)
			}
			if err := json.Unmarshal(item.Value, &result.Public); err != nil {
				return settingsdto.Settings[T]{}, fmt.Errorf("解析设置 %s 失败: %w", item.Key, err)
			}
		}
	}
	return result, nil
}

// SaveSettings 保存 public 和 private 两行配置（剥离 Channels，渠道只写 model_channels）。
func SaveSettings[T any](db *gorm.DB, settings settingsdto.Settings[T], now string) (settingsdto.Settings[T], error) {
	persistPrivate := settings.Private
	persistPrivate.Channels = nil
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
	items := []settingsdto.Setting{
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
	var item settingsdto.Setting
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
	item := settingsdto.Setting{Key: settingsdto.SettingKey(key), Value: append(json.RawMessage(nil), value...), CreatedAt: updatedAt, UpdatedAt: updatedAt}
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&item).Error
}
