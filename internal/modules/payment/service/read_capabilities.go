package service

import (
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentrepository "mfncanvas/internal/modules/payment/repository"

	"gorm.io/gorm"
)

func ListMembershipPeriodsFromPaymentOrders(store *gorm.DB, userID string, limit int) ([]paymentdto.MembershipPeriod, error) {
	return paymentrepository.NewStore(store).ListMembershipPeriodsFromPaymentOrders(userID, limit)
}

func CountPaymentOrdersByUser(store *gorm.DB, userID string) (int64, error) {
	return paymentrepository.NewStore(store).CountPaymentOrdersByUser(userID)
}

func ActivePaymentOrderCountForPlugin(store *gorm.DB, pluginID, pluginVersion string) (int64, error) {
	return paymentrepository.NewStore(store).ActivePaymentOrderCountForPlugin(pluginID, pluginVersion)
}
