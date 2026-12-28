package repository

import (
	"errors"
	canvasmodel "mfncanvas/internal/modules/canvas/model"

	"gorm.io/gorm"
)

func (store *Store) CanvasProjectDataBytesTx(tx *gorm.DB, projectID, userID string) (int64, error) {
	db, err := store.queryDB(tx)
	if err != nil {
		return 0, err
	}
	var size int64
	err = db.Model(&canvasmodel.CanvasProject{}).
		Select("COALESCE(OCTET_LENGTH(COALESCE(project_data, '')), 0)").
		Where("id = ? AND owner_key = ?", projectID, userID).
		Scan(&size).Error
	if err != nil {
		return 0, err
	}
	return size, nil
}
func (store *Store) queryDB(tx *gorm.DB) (*gorm.DB, error) {
	if tx == nil {
		return nil, errors.New("数据库连接未初始化")
	}
	return tx, nil
}
