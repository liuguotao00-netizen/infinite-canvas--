package payment

import (
	context "context"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	kernel "mfncanvas/internal/platform/kernel"
	http "net/http"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	UserFromContext func(ctx context.Context) (AuthUser, bool)
	PaymentUseCases PaymentUseCases
}

type PaymentUseCases struct {
	CreatePaymentOrder                     func(ctx context.Context, userID string, req paymentsvc.CreatePaymentOrderRequest) (paymentsvc.PaymentOrderCreateResult, error)
	ListEnabledPaymentProviders            func() ([]paymentsvc.EnabledPaymentProvider, error)
	RefreshPaymentOrderPay                 func(ctx context.Context, userID string, orderID string) (paymentsvc.PaymentOrderCreateResult, error)
	GetPaymentOrderForUser                 func(userID string, orderID string) (paymentdto.PaymentOrder, error)
	PaymentNotificationResponse            func(providerID string, success bool) (status int, contentType string, body string)
	AcceptPaymentNotification              func(ctx context.Context, providerID string, configID string, headers http.Header, rawBody []byte) error
	UserCreditsSummary                     func(userID string) (paymentsvc.UserCreditsSummaryView, error)
	ListMyPaymentOrders                    func(q kernel.Query, userID string) (paymentdto.PaymentOrderList, error)
	ListAdminPaymentOrders                 func(q kernel.Query) (paymentdto.PaymentOrderList, error)
	AdminPaymentProviders                  func() ([]paymentsvc.AdminPaymentProviderView, error)
	UpdatePaymentProviderConfig            func(actor AuthUser, providerID string, request paymentsvc.UpdatePaymentProviderConfigRequest) (*paymentsvc.AdminPaymentProviderView, error)
	AdminSyncPendingPaymentOrders          func(ctx context.Context, limit int) (paymentsvc.PaymentSyncPendingResult, error)
	AdminRunPaymentTradeBillReconciliation func(ctx context.Context, actorID string, req paymentsvc.RunPaymentReconciliationRequest) (*paymentdto.PaymentReconciliationRun, error)
	PublicPaymentSettings                  func() (paymentsvc.PublicPaymentSettingsView, error)
	AdminListPaymentReconciliationRuns     func(q kernel.Query) ([]paymentsvc.PaymentReconcileRunView, int64, error)
	AdminPaymentReconciliationDetail       func(runID string, result string, page, pageSize int) (paymentsvc.PaymentReconcileRunView, []paymentsvc.PaymentReconcileItemView, int64, int, int, error)
	AdminListPaymentAnomalies              func(ctx context.Context, query paymentsvc.PaymentAnomalyQuery) (paymentdto.PaymentAnomalyList, error)
	AdminPaymentAnomaly                    func(ctx context.Context, id string) (paymentdto.PaymentAnomaly, error)
	AdminResolvePaymentAnomaly             func(ctx context.Context, actorID, id string, req paymentsvc.ResolvePaymentAnomalyRequest) (*paymentdto.PaymentAnomaly, error)
	AdminSyncPaymentOrder                  func(ctx context.Context, orderID string) (paymentdto.PaymentOrder, error)
	AdminClosePaymentOrder                 func(ctx context.Context, orderID string) (paymentdto.PaymentOrder, error)
}
