package service

import (
	generationmodel "mfncanvas/internal/modules/generation/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func LockTaskStatus(tx *gorm.DB, id string) (string, error) {
	var state struct{ Status string }
	if err := tx.Model(&generationmodel.Task{}).Clauses(clause.Locking{Strength: "UPDATE"}).Select("status").Where("id = ?", id).Take(&state).Error; err != nil {
		return "", err
	}
	return state.Status, nil
}
