package service

import (
	"time"

	"gorm.io/gorm"

	billingservice "mfncanvas/internal/modules/billing/service"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
)

// MarkPaymentOrderClosedWithStatus 关单并在同一事务返还库存；已入账或已关闭幂等返回。
func MarkPaymentOrderClosedWithStatus(store *gorm.DB, id, providerStatus string) error {
	nowAt := time.Now().UTC().Format(time.RFC3339)
	return store.Transaction(func(tx *gorm.DB) error {
		order, err := paymentrepository.LockPaymentOrderByID(tx, id)
		if err != nil {
			return err
		}
		if order.Status == paymentdto.PaymentOrderStatusCredited ||
			order.Status == paymentdto.PaymentOrderStatusClosed ||
			order.Status == paymentdto.PaymentOrderStatusPaidAnomaly {
			return nil
		}
		reserved := order.StockReserved
		productID := order.ProductID
		if err := paymentrepository.CloseLockedPaymentOrder(tx, order, providerStatus, nowAt); err != nil {
			return err
		}
		if reserved {
			return billingservice.ReturnStock(tx, productID)
		}
		return nil
	})
}
