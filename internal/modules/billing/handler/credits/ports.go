package billing

import (
	context "context"
	billingsvc "mfncanvas/internal/modules/billing/service"
	kernel "mfncanvas/internal/platform/kernel"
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
	GetUserWallet          func(userID string, q kernel.Query) (billingsvc.WalletSummary, error)
	CheckinCredits         func(user AuthUser) (billingsvc.CheckinCreditsResult, error)
	ListAdminBillingOrders func(status string, keyword string, page int, pageSize int) (billingsvc.AdminBillingOrderList, error)
	ReconcileBillingOrder  func(actor AuthUser, orderID string, req billingsvc.AdminReconcileBillingRequest) (billingsvc.BillingReviewResult, error)
	BatchReviewOrders      func(actor AuthUser, req billingsvc.AdminBillingBatchReviewRequest) (billingsvc.BillingBatchReviewResult, error)
	SettleUncertainOrder   func(actor AuthUser, orderID string, req billingsvc.AdminSettlementEvidenceRequest) (billingsvc.BillingReviewResult, error)
	RefundUncertainOrder   func(actor AuthUser, orderID string, req billingsvc.AdminRefundUncertainRequest) (billingsvc.BillingReviewResult, error)
	RestoreRefundedOrder   func(actor AuthUser, orderID string, req billingsvc.AdminSettlementEvidenceRequest) (billingsvc.BillingReviewResult, error)
}

type MembershipUseCases struct {
	GetMembershipStatus      func(actor AuthUser) (MembershipStatusView, error)
	AdminSaveMembershipSales func(actor AuthUser, enabled bool) (MembershipSalesSetting, error)
	AdminSaveStorageSales    func(actor AuthUser, enabled bool) (StorageSalesSetting, error)
	AdminSaveMembershipCard  func(actor AuthUser, term string, card MembershipCard) (MembershipCard, error)
}

type RedeemUseCases struct {
	AdminCreateRedeemBatch  func(actor AuthUser, req billingsvc.CreateRedeemBatchRequest) (*billingsvc.CreateRedeemBatchResult, error)
	AdminListRedeemBatches  func(actor AuthUser) (billingsvc.AdminRedeemBatchList, error)
	AdminDisableRedeemBatch func(actor AuthUser, batchID string) error
	RedeemCode              func(actor AuthUser, plainCode string, clientIP string) (billingsvc.RedeemCodeResult, error)
}

type TopupProductUseCases struct {
	ListPublicTopupProducts func(kind string) ([]TopupProduct, error)
	AdminListTopupProducts  func(actor AuthUser, kind string) ([]TopupProduct, error)
	AdminSaveTopupProduct   func(actor AuthUser, req billingsvc.TopupProductRequest) (*TopupProduct, error)
	AdminDeleteTopupProduct func(actor AuthUser, id string) error
}
