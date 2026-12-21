package repository

import (
	"errors"
	storagedto "mfncanvas/internal/modules/storage/dto"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// StorageSettingID 是平台存储配置单行主键。
const StorageSettingID = "platform"

// GetStorageSetting 读取平台存储配置行；不存在返回 found=false。
func (store *Store) GetStorageSetting() (storagedto.StorageSetting, bool, error) {
	db := store.DB()
	var item storagedto.StorageSetting
	err := db.Where("id = ?", StorageSettingID).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return storagedto.StorageSetting{}, false, nil
	}
	return item, err == nil, err
}

// SaveStorageSettingTx 在给定事务内 UPSERT 平台存储配置行。
func (store *Store) SaveStorageSettingTx(tx *gorm.DB, item storagedto.StorageSetting) error {
	if tx == nil {
		tx = store.DB()
	}
	if strings.TrimSpace(item.ID) == "" {
		item.ID = StorageSettingID
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"value_json", "updated_at"}),
	}).Create(&item).Error
}
