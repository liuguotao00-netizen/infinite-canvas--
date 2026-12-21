package repository

import (
	paymentdto "mfncanvas/internal/modules/payment/dto"

	"gorm.io/gorm"
)

func ReservedSales(tx *gorm.DB, id string) (int64, error) {
	var sold int64
	if err := tx.Model(&paymentdto.PaymentOrder{}).Where("product_id = ? AND status IN ? AND stock_reserved = ?",
		id, []paymentdto.PaymentOrderStatus{
			paymentdto.PaymentOrderStatusCreated,
			paymentdto.PaymentOrderStatusPending,
			paymentdto.PaymentOrderStatusClosing,
			paymentdto.PaymentOrderStatusCredited,
		}, true).Count(&sold).Error; err != nil {
		return 0, err
	}
	return sold, nil
}
