package repository

import (
	"errors"

	"gorm.io/gorm"
	"mfncanvas/internal/model"
)

func CanvasShareForProject(userID, projectID string) (*model.CanvasShare, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var share model.CanvasShare
	err = db.Where("user_id = ? AND project_id = ?", userID, projectID).First(&share).Error
	if err != nil {
		return nil, err
	}
	return &share, nil
}

func CanvasShareByTokenHash(tokenHash string) (*model.CanvasShare, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var share model.CanvasShare
	err = db.Where("token_hash = ? AND enabled = ?", tokenHash, true).First(&share).Error
	if err != nil {
		return nil, err
	}
	return &share, nil
}

func SaveCanvasShare(share *model.CanvasShare) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Save(share).Error
}

func DeleteCanvasShare(userID, projectID string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Where("user_id = ? AND project_id = ?", userID, projectID).Delete(&model.CanvasShare{}).Error
}

func DeleteCanvasShareTx(tx *gorm.DB, userID, projectID string) error {
	return tx.Where("user_id = ? AND project_id = ?", userID, projectID).Delete(&model.CanvasShare{}).Error
}

func IsCanvasShareNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}
