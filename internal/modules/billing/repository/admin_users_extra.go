package repository

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
)

func (store *Store) CountCreditLedgerByUser(userID string) (int64, error) {
	db := store.DB()
	var err error
	var total int64
	err = db.Model(&billingdto.CreditLedgerEntry{}).Where("user_id = ?", userID).Count(&total).Error
	return total, err
}
