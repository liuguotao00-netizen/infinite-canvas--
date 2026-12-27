package bootstrap

import (
	"context"

	gorm "gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billinghandlercredits "mfncanvas/internal/modules/billing/handler/credits"
	billingsvc "mfncanvas/internal/modules/billing/service"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/shared/userprincipal"
)

func bindBillingHTTP(store *gorm.DB, billing billingBindings, membership billingsvc.MembershipService, topup billingsvc.TopupService, metrics *observability.Metrics) billinghandlercredits.Endpoints {
	return billinghandlercredits.Endpoints{
		UserFromContext: userssvc.UserFromContext,
		CreditOpsUseCases: billinghandlercredits.CreditOpsUseCases{
			GetUserWallet: func(ctx context.Context, userID string, q kernel.Query) (billingsvc.WalletSummary, error) {
				return billingsvc.GetUserWallet(store.WithContext(ctx), userID, q)
			},
			CheckinCredits: func(ctx context.Context, userID string) (billingsvc.CheckinCreditsResult, error) {
				return billingsvc.CheckinCredits(store.WithContext(ctx), userID)
			},
			ListAdminWalletLedger: func(q kernel.Query) (billingdto.CreditLedgerList, error) {
				return billingsvc.ListAdminWalletLedger(store, q)
			},
			ListAdminBillingOrders: func(ctx context.Context, status string, keyword string, page int, pageSize int) (billingsvc.AdminBillingOrderList, error) {
				return billingsvc.ListAdminBillingOrders(store.WithContext(ctx), billing.FailedTaskIDs, billing.TaskSnapshots, status, keyword, page, pageSize)
			},
			ReconcileBillingOrder: func(ctx context.Context, actor userprincipal.Actor, orderID string, req billingsvc.AdminReconcileBillingRequest) (billingsvc.BillingReviewResult, error) {
				opCtx, cancel := billingQueryContext(ctx)
				defer cancel()
				return billingsvc.ReconcileBillingOrderWithQuerierMetrics(opCtx, store.WithContext(opCtx), actor, orderID, req, billing.Querier, billing.TaskSnapshots, metrics)
			},
			BatchReviewOrders: func(ctx context.Context, actor userprincipal.Actor, req billingsvc.AdminBillingBatchReviewRequest) (billingsvc.BillingBatchReviewResult, error) {
				opCtx, cancel := billingQueryContext(ctx)
				defer cancel()
				return billingsvc.ReviewBillingOrdersWithQuerierMetrics(opCtx, store.WithContext(opCtx), actor, req, billing.Querier, billing.TaskSnapshots, metrics)
			},
			SettleUncertainOrder: func(ctx context.Context, actor userprincipal.Actor, orderID string, req billingsvc.AdminSettlementEvidenceRequest) (billingsvc.BillingReviewResult, error) {
				return billingsvc.SettleUncertainBillingOrderWithMetrics(store.WithContext(ctx), actor, orderID, req, billing.TaskSnapshots, metrics)
			},
			RefundUncertainOrder: func(ctx context.Context, actor userprincipal.Actor, orderID string, req billingsvc.AdminRefundUncertainRequest) (billingsvc.BillingReviewResult, error) {
				return billingsvc.RefundUncertainBillingOrderWithMetrics(store.WithContext(ctx), actor, orderID, req, billing.TaskSnapshots, metrics)
			},
			RestoreRefundedOrder: func(ctx context.Context, actor userprincipal.Actor, orderID string, req billingsvc.AdminSettlementEvidenceRequest) (billingsvc.BillingReviewResult, error) {
				return billingsvc.RestoreRefundedBillingChargeWithMetrics(store.WithContext(ctx), actor, orderID, req, billing.TaskSnapshots, metrics)
			},
		},
		MembershipUseCases: billinghandlercredits.MembershipUseCases{
			GetMembershipStatus:      membership.GetMembershipStatus,
			AdminSaveMembershipSales: membership.AdminSaveMembershipSales,
			AdminSaveStorageSales:    membership.AdminSaveStorageSales,
			AdminSaveMembershipCard:  membership.AdminSaveMembershipCard,
		},
		RedeemUseCases: billinghandlercredits.RedeemUseCases{
			AdminCreateRedeemBatch: func(actor userprincipal.Actor, req billingsvc.CreateRedeemBatchRequest) (*billingsvc.CreateRedeemBatchResult, error) {
				return billingsvc.AdminCreateRedeemBatch(store, actor, req)
			},
			AdminListRedeemBatches: func(actor userprincipal.Actor) (billingsvc.AdminRedeemBatchList, error) {
				return billingsvc.AdminListRedeemBatches(store, actor)
			},
			AdminDisableRedeemBatch: func(actor userprincipal.Actor, batchID string) error {
				return billingsvc.AdminDisableRedeemBatch(store, actor, batchID)
			},
			RedeemCode: func(actor userprincipal.Actor, plainCode string, clientIP string) (billingsvc.RedeemCodeResult, error) {
				return billingsvc.ApplyRedeemCode(store, actor, plainCode, clientIP)
			},
		},
		TopupProductUseCases: billinghandlercredits.TopupProductUseCases{
			ListPublicTopupProducts: topup.ListPublicTopupProducts,
			AdminListTopupProducts:  topup.AdminListTopupProducts,
			AdminSaveTopupProduct:   topup.AdminSaveTopupProduct,
			AdminDeleteTopupProduct: topup.AdminDeleteTopupProduct,
		},
	}
}
