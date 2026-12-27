package repository

import (
	billingmodel "mfncanvas/internal/modules/billing/model"
)

func (store *Store) CountCreditLedgerByUser(userID string) (int64, error) {
	db := store.DB()
	var err error
	var total int64
	err = db.Model(&billingmodel.CreditLedgerEntry{}).Where("user_id = ?", userID).Count(&total).Error
	return total, err
}
