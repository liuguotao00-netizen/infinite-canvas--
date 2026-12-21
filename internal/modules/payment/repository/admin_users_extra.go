package repository

import (
	paymentdto "mfncanvas/internal/modules/payment/dto"
)

func (store *Store) CountPaymentOrdersByUser(userID string) (int64, error) {
	db := store.DB()
	var err error
	var total int64
	err = db.Model(&paymentdto.PaymentOrder{}).Where("user_id = ?", userID).Count(&total).Error
	return total, err
}
