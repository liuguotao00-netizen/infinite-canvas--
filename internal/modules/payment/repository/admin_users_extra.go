package repository

import (
	paymentmodel "mfncanvas/internal/modules/payment/model"
)

func (store *Store) CountPaymentOrdersByUser(userID string) (int64, error) {
	db := store.DB()
	var err error
	var total int64
	err = db.Model(&paymentmodel.PaymentOrder{}).Where("user_id = ?", userID).Count(&total).Error
	return total, err
}
