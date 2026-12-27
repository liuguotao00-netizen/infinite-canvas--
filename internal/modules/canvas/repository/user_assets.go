package repository

import (
	canvasmodel "mfncanvas/internal/modules/canvas/model"

	"gorm.io/gorm"
)

func (store *Store) SumCanvasProjectDataBytes(userID string) (int64, error) {
	return store.SumCanvasProjectDataBytesTx(store.DB(), userID)
}

func (store *Store) SumCanvasProjectDataBytesTx(tx *gorm.DB, userID string) (int64, error) {
	db, err := store.queryDB(tx)
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&canvasmodel.CanvasProject{}).Select("COALESCE(SUM(OCTET_LENGTH(COALESCE(project_data, ''))), 0)").Where("owner_key = ?", userID).Scan(&total).Error
	return total, err
}

func (store *Store) CountCanvasProjects(userID string) (int64, error) {
	return store.CountCanvasProjectsTx(store.DB(), userID)
}

func (store *Store) CountCanvasProjectsTx(tx *gorm.DB, userID string) (int64, error) {
	db, err := store.queryDB(tx)
	if err != nil {
		return 0, err
	}
	var count int64
	err = db.Model(&canvasmodel.CanvasProject{}).Where("owner_key = ?", userID).Count(&count).Error
	return count, err
}
