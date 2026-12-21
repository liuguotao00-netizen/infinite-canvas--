package repository

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	"time"
)

func (store *Store) UpdateBillingOrderTaskID(orderID, taskID string) error {
	db := store.DB()
	return db.Model(&billingdto.BillingOrder{}).Where("id = ?", orderID).Updates(map[string]any{
		"task_id":    taskID,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}).Error
}
