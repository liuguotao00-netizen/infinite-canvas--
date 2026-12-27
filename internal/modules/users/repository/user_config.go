package repository

import (
	"errors"
	storagedto "mfncanvas/internal/modules/storage/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	"mfncanvas/internal/platform/database"
	sharedassets "mfncanvas/internal/shared/assets"
	"time"

	"gorm.io/gorm"
)

func UserConfigTimestamp() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func (store *Store) GetUserConfig(userID string) (usersmodel.UserConfig, bool, error) {
	db := store.DB()
	var err error

	var config usersmodel.UserConfig
	err = db.First(&config, "user_id = ?", userID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return usersmodel.UserConfig{}, false, nil
	}
	if err != nil {
		return usersmodel.UserConfig{}, false, err
	}
	return config, true, nil
}

func (store *Store) SaveUserConfig(config usersmodel.UserConfig) (usersmodel.UserConfig, error) {
	db := store.DB()
	config.UpdatedAt = UserConfigTimestamp()
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&config).Error; err != nil {
			return err
		}
		ids := sharedassets.ExtractResourceIDsFromTexts(config.ImageHistory)
		return database.SyncResourceReferencesTx(tx, storagedto.ResourceReferenceOwnerUserConfig, config.UserID, config.UserID, ids, time.Now().UTC())
	})
	return config, err
}
