package repository

import (
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 支付通知可能并发重放，依赖唯一键避免重复入账。
func InsertPurchasedGrant(tx *gorm.DB, grant *storagedto.UserStorageGrant) error {
	row := storagemodel.UserStorageGrant(*grant)
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "reference_key"}}, DoNothing: true}).Create(&row).Error
}
