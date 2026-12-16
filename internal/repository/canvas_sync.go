package repository

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func UpsertCanvasEditLease(lease model.CanvasEditLease) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "user_id"},
			{Name: "canvas_id"},
			{Name: "node_id"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"session_id",
			"token",
			"expires_at",
		}),
	}).Create(&lease).Error
}

func GetCanvasEditLease(userID, canvasID, nodeID string) (model.CanvasEditLease, error) {
	db, err := DB()
	if err != nil {
		return model.CanvasEditLease{}, err
	}
	var lease model.CanvasEditLease
	err = db.First(&lease, "user_id = ? AND canvas_id = ? AND node_id = ?", userID, canvasID, nodeID).Error
	return lease, err
}

func ListCanvasEditLeases(userID, canvasID string, now time.Time) ([]model.CanvasEditLease, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var leases []model.CanvasEditLease
	err = db.Where(
		"user_id = ? AND canvas_id = ? AND expires_at > ?",
		userID, canvasID, now,
	).Find(&leases).Error
	return leases, err
}

func DeleteCanvasEditLease(userID, canvasID, nodeID, sessionID, token string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	tx := db.Where(
		"user_id = ? AND canvas_id = ? AND node_id = ? AND session_id = ?",
		userID, canvasID, nodeID, sessionID,
	)
	if strings.TrimSpace(token) != "" {
		tx = tx.Where("token = ?", token)
	}
	return tx.Delete(&model.CanvasEditLease{}).Error
}

func FindCanvasMutationReceipt(userID, canvasID, mutationID string) (model.CanvasMutationReceipt, bool, error) {
	db, err := DB()
	if err != nil {
		return model.CanvasMutationReceipt{}, false, err
	}
	var receipt model.CanvasMutationReceipt
	err = db.Where(
		"user_id = ? AND canvas_id = ? AND mutation_id = ?",
		userID, canvasID, mutationID,
	).First(&receipt).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.CanvasMutationReceipt{}, false, nil
	}
	return receipt, err == nil, err
}

func SaveCanvasMutationReceipt(receipt model.CanvasMutationReceipt) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Create(&receipt).Error
}
