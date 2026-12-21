package bootstrap

import (
	"context"
	kernel "mfncanvas/internal/platform/kernel"

	gorm "gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billinghandlercredits "mfncanvas/internal/modules/billing/handler/credits"
	billingsvc "mfncanvas/internal/modules/billing/service"
	usersdto "mfncanvas/internal/modules/users/dto"

	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/observability"
)

func bindBillingHTTP(store *gorm.DB, billing billingBindings, membership billingsvc.MembershipService, topup billingsvc.TopupService, metrics *observability.Metrics) billinghandlercredits.Endpoints {
	return billinghandlercredits.Endpoints{
		UserFromContext: func(ctx context.Context) (billinghandlercredits.AuthUser, bool) {
			result0, result1 := userssvc.UserFromContext(ctx)
			return result0, result1
		},
		CreditOpsUseCases: billinghandlercredits.CreditOpsUseCases{
			GetUserWallet: func(userID string, q kernel.Query) (billingsvc.WalletSummary, error) {
				return billingsvc.GetUserWallet(store, userID, q)
			},
			CheckinCredits: func(user billinghandlercredits.AuthUser) (billingsvc.CheckinCreditsResult, error) {
				return billingsvc.CheckinCredits(store, user.ID)
			},
			ListAdminBillingOrders: func(status string, keyword string, page int, pageSize int) (billingsvc.AdminBillingOrderList, error) {
				return billingsvc.ListAdminBillingOrders(store, billing.FailedTaskIDs, billing.TaskSnapshots, status, keyword, page, pageSize)
			},
			ReconcileBillingOrder: func(actor billinghandlercredits.AuthUser, orderID string, req billingsvc.AdminReconcileBillingRequest) (billingsvc.BillingReviewResult, error) {
				ctx, cancel := billingQueryContext()
				defer cancel()
				return billingsvc.ReconcileBillingOrderWithQuerierMetrics(ctx, store, usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, orderID, req, billing.Querier, billing.TaskSnapshots, metrics)
			},
			BatchReviewOrders: func(actor billinghandlercredits.AuthUser, req billingsvc.AdminBillingBatchReviewRequest) (billingsvc.BillingBatchReviewResult, error) {
				ctx, cancel := billingQueryContext()
				defer cancel()
				return billingsvc.ReviewBillingOrdersWithQuerierMetrics(ctx, store, usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, req, billing.Querier, billing.TaskSnapshots, metrics)
			},
			SettleUncertainOrder: func(actor billinghandlercredits.AuthUser, orderID string, req billingsvc.AdminSettlementEvidenceRequest) (billingsvc.BillingReviewResult, error) {
				return billingsvc.SettleUncertainBillingOrderWithMetrics(store, usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, orderID, req, billing.TaskSnapshots, metrics)
			},
			RefundUncertainOrder: func(actor billinghandlercredits.AuthUser, orderID string, req billingsvc.AdminRefundUncertainRequest) (billingsvc.BillingReviewResult, error) {
				return billingsvc.RefundUncertainBillingOrderWithMetrics(store, usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, orderID, req, billing.TaskSnapshots, metrics)
			},
			RestoreRefundedOrder: func(actor billinghandlercredits.AuthUser, orderID string, req billingsvc.AdminSettlementEvidenceRequest) (billingsvc.BillingReviewResult, error) {
				return billingsvc.RestoreRefundedBillingChargeWithMetrics(store, usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, orderID, req, billing.TaskSnapshots, metrics)
			},
		},
		MembershipUseCases: billinghandlercredits.MembershipUseCases{
			GetMembershipStatus: func(actor billinghandlercredits.AuthUser) (billinghandlercredits.MembershipStatusView, error) {
				result0, result1 := membership.GetMembershipStatus(billingActor(actor))
				return toBillingMembershipStatusView(result0), result1
			},
			AdminSaveMembershipSales: func(actor billinghandlercredits.AuthUser, enabled bool) (billinghandlercredits.MembershipSalesSetting, error) {
				result0, result1 := membership.AdminSaveMembershipSales(billingActor(actor), enabled)
				return billinghandlercredits.MembershipSalesSetting(result0), result1
			},
			AdminSaveStorageSales: func(actor billinghandlercredits.AuthUser, enabled bool) (billinghandlercredits.StorageSalesSetting, error) {
				result0, result1 := membership.AdminSaveStorageSales(billingActor(actor), enabled)
				return billinghandlercredits.StorageSalesSetting(result0), result1
			},
			AdminSaveMembershipCard: func(actor billinghandlercredits.AuthUser, term string, card billinghandlercredits.MembershipCard) (billinghandlercredits.MembershipCard, error) {
				result0, result1 := membership.AdminSaveMembershipCard(billingActor(actor), term, billingdto.MembershipCard(card))
				return billinghandlercredits.MembershipCard(result0), result1
			},
		},
		RedeemUseCases: billinghandlercredits.RedeemUseCases{
			AdminCreateRedeemBatch: func(actor billinghandlercredits.AuthUser, req billingsvc.CreateRedeemBatchRequest) (*billingsvc.CreateRedeemBatchResult, error) {
				return billingsvc.AdminCreateRedeemBatch(store, billingActor(actor), req)
			},
			AdminListRedeemBatches: func(actor billinghandlercredits.AuthUser) (billingsvc.AdminRedeemBatchList, error) {
				return billingsvc.AdminListRedeemBatches(store, billingActor(actor))
			},
			AdminDisableRedeemBatch: func(actor billinghandlercredits.AuthUser, batchID string) error {
				return billingsvc.AdminDisableRedeemBatch(store, billingActor(actor), batchID)
			},
			RedeemCode: func(actor billinghandlercredits.AuthUser, plainCode string, clientIP string) (billingsvc.RedeemCodeResult, error) {
				return billingsvc.ApplyRedeemCode(store, billingActor(actor), plainCode, clientIP)
			},
		},
		TopupProductUseCases: billinghandlercredits.TopupProductUseCases{
			ListPublicTopupProducts: func(kind string) ([]billinghandlercredits.TopupProduct, error) {
				result0, result1 := topup.ListPublicTopupProducts(kind)
				return projectSlice(result0, func(value billingdto.TopupProduct) billinghandlercredits.TopupProduct {
					return toBillingTopupProduct(value)
				}), result1
			},
			AdminListTopupProducts: func(actor billinghandlercredits.AuthUser, kind string) ([]billinghandlercredits.TopupProduct, error) {
				result0, result1 := topup.AdminListTopupProducts(billingActor(actor), kind)
				return projectSlice(result0, func(value billingdto.TopupProduct) billinghandlercredits.TopupProduct {
					return toBillingTopupProduct(value)
				}), result1
			},
			AdminSaveTopupProduct: func(actor billinghandlercredits.AuthUser, req billingsvc.TopupProductRequest) (*billinghandlercredits.TopupProduct, error) {
				result0, result1 := topup.AdminSaveTopupProduct(billingActor(actor), req)
				return projectPointer(result0, func(value billingdto.TopupProduct) billinghandlercredits.TopupProduct {
					return toBillingTopupProduct(value)
				}), result1
			},
			AdminDeleteTopupProduct: func(actor billinghandlercredits.AuthUser, id string) error {
				return topup.AdminDeleteTopupProduct(billingActor(actor), id)
			},
		},
	}
}

func billingActor(actor billinghandlercredits.AuthUser) usersdto.Actor {
	return usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}
}

func toBillingMembershipStatusView(v billingdto.MembershipStatusView) billinghandlercredits.MembershipStatusView {
	return billinghandlercredits.MembershipStatusView{
		SalesEnabled:        v.SalesEnabled,
		StorageSalesEnabled: v.StorageSalesEnabled,
		BaseGroup:           v.BaseGroup,
		EffectiveGroup:      v.EffectiveGroup,
		EndsAt:              v.EndsAt,
		Periods: projectSlice(v.Periods, func(value billingdto.MembershipPeriod) billinghandlercredits.MembershipPeriod {
			return billinghandlercredits.MembershipPeriod(value)
		}),
		Cards: projectSlice(v.Cards, func(value billingdto.MembershipCardView) billinghandlercredits.MembershipCard {
			return billinghandlercredits.MembershipCard(value)
		}),
		AllCards: projectSlice(v.AllCards, func(value billingdto.MembershipCardView) billinghandlercredits.MembershipCard {
			return billinghandlercredits.MembershipCard(value)
		}),
	}
}

func toBillingTopupProduct(v billingdto.TopupProduct) billinghandlercredits.TopupProduct {
	return billinghandlercredits.TopupProduct{
		ID:                  v.ID,
		Name:                v.Name,
		Description:         v.Description,
		Kind:                billinghandlercredits.TopupProductKind(v.Kind),
		AmountFen:           v.AmountFen,
		Currency:            v.Currency,
		CreditsMicrocredits: v.CreditsMicrocredits,
		StorageBytes:        v.StorageBytes,
		StorageDurationDays: v.StorageDurationDays,
		MembershipGroup:     v.MembershipGroup,
		MembershipDays:      v.MembershipDays,
		Enabled:             v.Enabled,
		SortOrder:           v.SortOrder,
		SaleStrategy:        billinghandlercredits.TopupSaleStrategy(v.SaleStrategy),
		PeriodDays:          v.PeriodDays,
		PeriodPurchaseLimit: v.PeriodPurchaseLimit,
		StockTotal:          v.StockTotal,
		StockRemaining:      v.StockRemaining,
		SaleStartAt:         v.SaleStartAt,
		SaleEndAt:           v.SaleEndAt,
		SaleStatus:          v.SaleStatus,
		CanPurchase:         v.CanPurchase,
		CreatedAt:           v.CreatedAt,
		UpdatedAt:           v.UpdatedAt,
	}
}
