package repository

import (
	"errors"
	usersdto "mfncanvas/internal/modules/users/dto"
	"time"

	"gorm.io/gorm"
)

func UserConfigTimestamp() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func (store *Store) GetUserConfig(userID string) (usersdto.UserConfig, bool, error) {
	db := store.DB()
	var err error

	var config usersdto.UserConfig
	err = db.First(&config, "user_id = ?", userID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return usersdto.UserConfig{}, false, nil
	}
	if err != nil {
		return usersdto.UserConfig{}, false, err
	}
	return config, true, nil
}

func (store *Store) SaveUserConfig(config usersdto.UserConfig) (usersdto.UserConfig, error) {
	db := store.DB()

	config.UpdatedAt = UserConfigTimestamp()
	return config, db.Save(&config).Error
}
