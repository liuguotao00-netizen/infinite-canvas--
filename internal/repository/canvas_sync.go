package repository

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"mfncanvas/internal/model"
)

var ErrCanvasEditLease = errors.New("节点正在其他窗口编辑，或编辑权限已过期；本地草稿已保留")

func UpsertCanvasEditLease(lease model.CanvasEditLease) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return UpsertCanvasEditLeaseTx(db, lease)
}

func UpsertCanvasEditLeaseTx(db *gorm.DB, lease model.CanvasEditLease) error {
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
	return GetCanvasEditLeaseTx(db, userID, canvasID, nodeID)
}

func GetCanvasEditLeaseTx(db *gorm.DB, userID, canvasID, nodeID string) (model.CanvasEditLease, error) {
	var lease model.CanvasEditLease
	err := db.First(&lease, "user_id = ? AND canvas_id = ? AND node_id = ?", userID, canvasID, nodeID).Error
	return lease, err
}

func ListCanvasEditLeases(userID, canvasID string, now time.Time) ([]model.CanvasEditLease, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	return ListCanvasEditLeasesTx(db, userID, canvasID, now)
}

func ListCanvasEditLeasesTx(db *gorm.DB, userID, canvasID string, now time.Time) ([]model.CanvasEditLease, error) {
	var leases []model.CanvasEditLease
	err := db.Where(
		"user_id = ? AND canvas_id = ? AND expires_at > ?",
		userID, canvasID, now,
	).Find(&leases).Error
	return leases, err
}

func DeleteCanvasEditLeasesForCanvasTx(db *gorm.DB, userID, canvasID string) error {
	return db.Where("user_id = ? AND canvas_id = ?", userID, canvasID).Delete(&model.CanvasEditLease{}).Error
}

func ChangeCanvasEditLeaseTx(db *gorm.DB, userID, canvasID string, proof model.CanvasEditProof, action, newToken string, now time.Time) (*model.CanvasEditLease, error) {
	var current model.CanvasEditLease
	err := db.First(&current, "user_id = ? AND canvas_id = ? AND node_id = ?", userID, canvasID, proof.NodeID).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	active := err == nil && current.ExpiresAt.After(now)
	matches := active && current.SessionID == proof.SessionID && current.Token == proof.Token
	if action == "release" {
		if !matches {
			return nil, ErrCanvasEditLease
		}
		return nil, db.Delete(&current).Error
	}
	if action == "renew" && !matches {
		return nil, ErrCanvasEditLease
	}
	if action == "acquire" && active && !matches {
		return nil, ErrCanvasEditLease
	}
	if !active {
		current = model.CanvasEditLease{UserID: userID, CanvasID: canvasID, NodeID: proof.NodeID, SessionID: proof.SessionID, Token: newToken}
	}
	current.ExpiresAt = now.Add(30 * time.Second)
	if err := db.Save(&current).Error; err != nil {
		return nil, err
	}
	return &current, nil
}

func FinalizeCanvasMutationReceiptTx(db *gorm.DB, receipt model.CanvasMutationReceipt) error {
	if receipt.ResultJSON == "" {
		return errors.New("canvas mutation receipt requires a committed result")
	}
	result := db.Model(&model.CanvasMutationReceipt{}).Where("id = ? AND payload_digest = ?", receipt.ID, receipt.PayloadDigest).
		Updates(map[string]any{"result_json": receipt.ResultJSON, "revision": receipt.Revision})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("canvas mutation receipt was not finalized")
	}
	return nil
}

func FindCanvasMutationReceipt(userID, canvasID, mutationID string) (model.CanvasMutationReceipt, bool, error) {
	db, err := DB()
	if err != nil {
		return model.CanvasMutationReceipt{}, false, err
	}
	return FindCanvasMutationReceiptTx(db, userID, canvasID, mutationID)
}

func FindCanvasMutationReceiptTx(db *gorm.DB, userID, canvasID, mutationID string) (model.CanvasMutationReceipt, bool, error) {
	var receipt model.CanvasMutationReceipt
	err := db.Where(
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
	return SaveCanvasMutationReceiptTx(db, receipt)
}

func SaveCanvasMutationReceiptTx(db *gorm.DB, receipt model.CanvasMutationReceipt) error {
	return db.Create(&receipt).Error
}

func TryCreateCanvasMutationReceiptTx(db *gorm.DB, receipt model.CanvasMutationReceipt) (bool, error) {
	result := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "canvas_id"}, {Name: "mutation_id"}},
		DoNothing: true,
	}).Create(&receipt)
	return result.RowsAffected == 1, result.Error
}
