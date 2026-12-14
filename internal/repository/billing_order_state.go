package repository

import (
	"time"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

func updateBillingOrderState(tx *gorm.DB, order *model.BillingOrder, updates map[string]any) error {
	if order == nil {
		return ErrBillingStateConflict
	}
	status := order.Status
	result := tx.Model(&model.BillingOrder{}).Where("id = ? AND status = ?", order.ID, status).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrBillingStateConflict
	}
	if v, ok := updates["status"].(string); ok {
		order.Status = v
	}
	return nil
}

func RecordBillingResolution(orderID, actorUserID, note string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		order, err := LockBillingOrder(tx, orderID)
		if err != nil {
			return err
		}
		return updateBillingOrderState(tx, order, map[string]any{
			"resolved_by":     actorUserID,
			"resolution_note": note,
			"updated_at":      time.Now().UTC().Format(time.RFC3339),
		})
	})
}