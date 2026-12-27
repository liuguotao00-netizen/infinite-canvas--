package repository

import (
	billingmodel "mfncanvas/internal/modules/billing/model"
	"time"
)

func (store *Store) UpdateBillingOrderTaskID(orderID, taskID string) error {
	db := store.DB()
	return db.Model(&billingmodel.BillingOrder{}).Where("id = ?", orderID).Updates(map[string]any{
		"task_id":    taskID,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}).Error
}
