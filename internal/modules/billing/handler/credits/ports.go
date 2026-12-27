package billing

import (
	context "context"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	kernel "mfncanvas/internal/platform/kernel"
	userprincipal "mfncanvas/internal/shared/userprincipal"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	UserFromContext      func(ctx context.Context) (AuthUser, bool)
	CreditOpsUseCases    CreditOpsUseCases
	MembershipUseCases   MembershipUseCases
	RedeemUseCases       RedeemUseCases
	TopupProductUseCases TopupProductUseCases
}

type CreditOpsUseCases struct {
	GetUserWallet          func(ctx context.Context, userID string, q kernel.Query) (billingsvc.WalletSummary, error)
	CheckinCredits         func(ctx context.Context, userID string) (billingsvc.CheckinCreditsResult, error)
	ListAdminWalletLedger  func(q kernel.Query) (billingdto.CreditLedgerList, error)
	ListAdminBillingOrders func(ctx context.Context, status string, keyword string, page int, pageSize int) (billingsvc.AdminBillingOrderList, error)
	ReconcileBillingOrder  func(ctx context.Context, actor userprincipal.Actor, orderID string, req billingsvc.AdminReconcileBillingRequest) (billingsvc.BillingReviewResult, error)
	BatchReviewOrders      func(ctx context.Context, actor userprincipal.Actor, req billingsvc.AdminBillingBatchReviewRequest) (billingsvc.BillingBatchReviewResult, error)
	SettleUncertainOrder   func(ctx context.Context, actor userprincipal.Actor, orderID string, req billingsvc.AdminSettlementEvidenceRequest) (billingsvc.BillingReviewResult, error)
	RefundUncertainOrder   func(ctx context.Context, actor userprincipal.Actor, orderID string, req billingsvc.AdminRefundUncertainRequest) (billingsvc.BillingReviewResult, error)
	RestoreRefundedOrder   func(ctx context.Context, actor userprincipal.Actor, orderID string, req billingsvc.AdminSettlementEvidenceRequest) (billingsvc.BillingReviewResult, error)
}

type MembershipUseCases struct {
	GetMembershipStatus      func(actor userprincipal.Actor) (billingdto.MembershipStatusView, error)
	AdminSaveMembershipSales func(actor userprincipal.Actor, enabled bool) (billingdto.MembershipSalesSetting, error)
	AdminSaveStorageSales    func(actor userprincipal.Actor, enabled bool) (billingdto.StorageSalesSetting, error)
	AdminSaveMembershipCard  func(actor userprincipal.Actor, term string, card billingdto.MembershipCard) (billingdto.MembershipCard, error)
}

type RedeemUseCases struct {
	AdminCreateRedeemBatch  func(actor userprincipal.Actor, req billingsvc.CreateRedeemBatchRequest) (*billingsvc.CreateRedeemBatchResult, error)
	AdminListRedeemBatches  func(actor userprincipal.Actor) (billingsvc.AdminRedeemBatchList, error)
	AdminDisableRedeemBatch func(actor userprincipal.Actor, batchID string) error
	RedeemCode              func(actor userprincipal.Actor, plainCode string, clientIP string) (billingsvc.RedeemCodeResult, error)
}

type TopupProductUseCases struct {
	ListPublicTopupProducts func(kind string) ([]billingdto.TopupProduct, error)
	AdminListTopupProducts  func(actor userprincipal.Actor, kind string) ([]billingdto.TopupProduct, error)
	AdminSaveTopupProduct   func(actor userprincipal.Actor, req billingsvc.TopupProductRequest) (*billingdto.TopupProduct, error)
	AdminDeleteTopupProduct func(actor userprincipal.Actor, id string) error
}
