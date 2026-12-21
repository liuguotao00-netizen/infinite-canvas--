package repository

import (
	"errors"
	canvasmodel "mfncanvas/internal/modules/canvas/model"

	"gorm.io/gorm"
)

func (store *Store) CanvasShareForProject(userID, projectID string) (*canvasmodel.CanvasShare, error) {
	db := store.DB()
	var err error
	var share canvasmodel.CanvasShare
	err = db.Where("owner_key = ? AND project_id = ?", userID, projectID).First(&share).Error
	if err != nil {
		return nil, err
	}
	return &share, nil
}

func (store *Store) CanvasShareByTokenHash(tokenHash string) (*canvasmodel.CanvasShare, error) {
	db := store.DB()
	var err error
	var share canvasmodel.CanvasShare
	err = db.Where("token_hash = ? AND enabled = ?", tokenHash, true).First(&share).Error
	if err != nil {
		return nil, err
	}
	return &share, nil
}

func (store *Store) SaveCanvasShare(share *canvasmodel.CanvasShare) error {
	db := store.DB()
	return db.Save(share).Error
}

func (store *Store) DeleteCanvasShare(userID, projectID string) error {
	db := store.DB()
	return db.Where("owner_key = ? AND project_id = ?", userID, projectID).Delete(&canvasmodel.CanvasShare{}).Error
}

func DeleteCanvasShareTx(tx *gorm.DB, userID, projectID string) error {
	return tx.Where("owner_key = ? AND project_id = ?", userID, projectID).Delete(&canvasmodel.CanvasShare{}).Error
}

func IsCanvasShareNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}
