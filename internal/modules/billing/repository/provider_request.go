package repository

import (
	billingdto "mfncanvas/internal/modules/billing/dto"

	"strings"
	"time"
)

func (store *Store) UpdateBillingOrderProviderRequestID(orderID, providerRequestID string) error {
	orderID = strings.TrimSpace(orderID)
	providerRequestID = strings.TrimSpace(providerRequestID)
	if orderID == "" || providerRequestID == "" {
		return nil
	}
	db := store.DB()
	return db.Model(&billingdto.BillingOrder{}).Where("id = ? AND (provider_request_id = '' OR provider_request_id IS NULL)", orderID).Updates(map[string]any{
		"provider_request_id": providerRequestID,
		"updated_at":          time.Now().UTC().Format(time.RFC3339),
	}).Error
}

// BillingOrderHasSuccessfulCreate 报告该账单是否已有成功的创建调用。
