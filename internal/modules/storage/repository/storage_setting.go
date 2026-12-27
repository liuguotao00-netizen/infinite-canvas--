package repository

import (
	"errors"
	storagemodel "mfncanvas/internal/modules/storage/model"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// StorageSettingID 是平台存储配置单行主键。
const StorageSettingID = "platform"

// GetStorageSetting 读取平台存储配置行；不存在返回 found=false。
func (store *Store) GetStorageSetting() (storagemodel.StorageSetting, bool, error) {
	db := store.DB()
	var item storagemodel.StorageSetting
	err := db.Where("id = ?", StorageSettingID).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return storagemodel.StorageSetting{}, false, nil
	}
	return item, err == nil, err
}

// GetStorageSettingForUpdateTx 在事务内以 FOR UPDATE 行锁读取平台存储配置行，防止并发覆写丢失更新。
func (store *Store) GetStorageSettingForUpdateTx(tx *gorm.DB) (storagemodel.StorageSetting, bool, error) {
	db, err := store.queryDB(tx)
	if err != nil {
		return storagemodel.StorageSetting{}, false, err
	}
	var item storagemodel.StorageSetting
	err = db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", StorageSettingID).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return storagemodel.StorageSetting{}, false, nil
	}
	return item, err == nil, err
}

// SaveStorageSettingTx 在给定事务内 UPSERT 平台存储配置行。
func (store *Store) SaveStorageSettingTx(tx *gorm.DB, item storagemodel.StorageSetting) error {
	db, err := store.queryDB(tx)
	if err != nil {
		return err
	}
	if strings.TrimSpace(item.ID) == "" {
		item.ID = StorageSettingID
	}
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"value_json", "updated_at"}),
	}).Create(&item).Error
}
