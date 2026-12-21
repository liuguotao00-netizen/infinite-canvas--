package bootstrap

import (
	context "context"

	gorm "gorm.io/gorm"

	paymentapp "mfncanvas/internal/modules/payment/application"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymenthandler "mfncanvas/internal/modules/payment/handler"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
)

func bindPaymentHTTP(store *gorm.DB, paymentApp paymentapp.Service) paymenthandler.Endpoints {
	return paymenthandler.Endpoints{
		UserFromContext: func(ctx context.Context) (paymenthandler.AuthUser, bool) {
			return userssvc.UserFromContext(ctx)
		},
		PaymentUseCases: paymenthandler.PaymentUseCases{
			CreatePaymentOrder:          paymentApp.CreatePaymentOrderContext,
			ListEnabledPaymentProviders: paymentApp.ListEnabledPaymentProviders,
			RefreshPaymentOrderPay:      paymentApp.RefreshPaymentOrderPayContext,
			GetPaymentOrderForUser:      paymentApp.GetPaymentOrderForUser,
			PaymentNotificationResponse: paymentApp.PaymentNotificationResponse,
			AcceptPaymentNotification:   paymentApp.AcceptPaymentNotificationContext,
			UserCreditsSummary:          paymentApp.UserCreditsSummary,
			ListMyPaymentOrders: func(q kernel.Query, userID string) (paymentdto.PaymentOrderList, error) {
				return paymentsvc.ListMyPaymentOrders(store, q, userID)
			},
			ListAdminPaymentOrders: func(q kernel.Query) (paymentdto.PaymentOrderList, error) {
				return paymentsvc.ListAdminPaymentOrders(store, q)
			},
			AdminPaymentProviders: paymentApp.AdminPaymentProviders,
			UpdatePaymentProviderConfig: func(actor paymenthandler.AuthUser, providerID string, request paymentsvc.UpdatePaymentProviderConfigRequest) (*paymentsvc.AdminPaymentProviderView, error) {
				return paymentApp.UpdatePaymentProviderConfig(actor.ID, providerID, request)
			},
			AdminSyncPendingPaymentOrders:          paymentApp.AdminSyncPendingPaymentOrdersContext,
			AdminRunPaymentTradeBillReconciliation: paymentApp.AdminRunPaymentTradeBillReconciliationContext,
			PublicPaymentSettings:                  paymentApp.PublicPaymentSettings,
			AdminListPaymentReconciliationRuns: func(q kernel.Query) ([]paymentsvc.PaymentReconcileRunView, int64, error) {
				return paymentsvc.AdminListPaymentReconciliationRuns(store, q)
			},
			AdminPaymentReconciliationDetail: paymentApp.AdminPaymentReconciliationDetail,
			AdminListPaymentAnomalies: func(_ context.Context, query paymentsvc.PaymentAnomalyQuery) (paymentdto.PaymentAnomalyList, error) {
				return paymentApp.AdminListPaymentAnomalies(query)
			},
			AdminPaymentAnomaly: func(_ context.Context, id string) (paymentdto.PaymentAnomaly, error) {
				return paymentApp.AdminPaymentAnomaly(id)
			},
			AdminResolvePaymentAnomaly: func(_ context.Context, actorID, id string, req paymentsvc.ResolvePaymentAnomalyRequest) (*paymentdto.PaymentAnomaly, error) {
				return paymentApp.AdminResolvePaymentAnomaly(actorID, id, req)
			},
			AdminSyncPaymentOrder:  paymentApp.AdminSyncPaymentOrderContext,
			AdminClosePaymentOrder: paymentApp.AdminClosePaymentOrderContext,
		},
	}
}
