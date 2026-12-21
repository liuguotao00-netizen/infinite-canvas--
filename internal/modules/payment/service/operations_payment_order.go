package service

import (
	kernel "mfncanvas/internal/platform/kernel"

	gorm "gorm.io/gorm"

	paymentdto "mfncanvas/internal/modules/payment/dto"

	paymentrepository "mfncanvas/internal/modules/payment/repository"
)

func ListMyPaymentOrders(store *gorm.DB, q kernel.Query, userID string) (paymentdto.PaymentOrderList, error) {
	items, total, err := paymentrepository.NewStore(store).ListPaymentOrders(nil, q, userID)
	if err != nil {
		return paymentdto.PaymentOrderList{}, err
	}
	for i := range items {
		items[i].NotifyRaw = ""
		items[i].CheckoutValue = ""
	}
	return paymentdto.PaymentOrderList{Items: items, Total: int(total)}, nil
}

func ListAdminPaymentOrders(store *gorm.DB, q kernel.Query) (paymentdto.PaymentOrderList, error) {
	directory, err := userDirectory(store)
	if err != nil {
		return paymentdto.PaymentOrderList{}, err
	}
	items, total, err := paymentrepository.NewStore(store).ListPaymentOrders(directory, q, "")
	if err != nil {
		return paymentdto.PaymentOrderList{}, err
	}
	for i := range items {
		items[i].NotifyRaw = ""
		items[i].CheckoutValue = ""
	}
	return paymentdto.PaymentOrderList{Items: items, Total: int(total)}, nil
}
