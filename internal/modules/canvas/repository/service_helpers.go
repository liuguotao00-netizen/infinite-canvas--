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
	var project canvasmodel.CanvasProject
	err = db.Select("project_data").Where("id = ? AND owner_key = ?", projectID, userID).First(&project).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return int64(len(project.ProjectData)), nil
}
func (store *Store) queryDB(tx *gorm.DB) (*gorm.DB, error) {
	if tx == nil {
		return nil, errors.New("数据库连接未初始化")
	}
	return tx, nil
}
