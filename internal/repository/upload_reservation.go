package repository

import (
	"errors"
	"time"

	"mfncanvas/internal/model"
	"gorm.io/gorm"
)

func CreateUploadReservation(item *model.UploadReservation) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Create(item).Error
}

func GetUploadReservation(id string) (*model.UploadReservation, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var item model.UploadReservation
	if err := db.Where("id = ?", id).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("上传会话不存在")
		}
		return nil, err
	}
	return &item, nil
}

func ConsumeUploadReservation(id string, at time.Time) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.UploadReservation{}).Where("id = ? AND consumed_at = ''", id).
		Update("consumed_at", at.UTC().Format(time.RFC3339)).Error
}

func CountActiveUploadReservations(userID string, now time.Time) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var count int64
	err = db.Model(&model.UploadReservation{}).
		Where("user_id = ? AND consumed_at = '' AND expires_at > ?", userID, now.UTC().Format(time.RFC3339)).
		Count(&count).Error
	return count, err
}
