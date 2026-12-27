package billing

import (
	billingsvc "mfncanvas/internal/modules/billing/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strconv"
)

// GetWallet 返回当前用户钱包余额与流水筛选结果。
func (endpoints Endpoints) GetWallet(w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
		return
	}
	summary, err := endpoints.CreditOpsUseCases.GetUserWallet(r.Context(), user.ID, httpx.ParseQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, summary)
}

// WalletCheckin 当前用户每日签到领取积分。
func (endpoints Endpoints) WalletCheckin(w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
		return
	}
	result, err := endpoints.CreditOpsUseCases.CheckinCredits(r.Context(), user.ID)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminCreditLogs 管理端查询全局积分流水。
func (endpoints Endpoints) AdminCreditLogs(w http.ResponseWriter, r *http.Request) {
	logs, err := endpoints.CreditOpsUseCases.ListAdminWalletLedger(httpx.ParseQuery(r))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, logs)
}

// AdminBillingOrders 管理端分页查询计费订单。
func (endpoints Endpoints) AdminBillingOrders(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	result, err := endpoints.CreditOpsUseCases.ListAdminBillingOrders(r.Context(), r.URL.Query().Get("status"), r.URL.Query().Get("keyword"), page, pageSize)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminReconcileBillingOrder 管理员发起单条账单核查；活动任务只返回核查状态，不直接改账。
func (endpoints Endpoints) AdminReconcileBillingOrder(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
		return
	}
	var body billingsvc.AdminReconcileBillingRequest
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	result, err := endpoints.CreditOpsUseCases.ReconcileBillingOrder(r.Context(), actor.Actor(), id, body)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminSettleUncertainBillingOrder 管理员人工核对结算待核对账单（必须提供金额/时长/Token 证据与备注）。
func (endpoints Endpoints) AdminSettleUncertainBillingOrder(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
		return
	}
	var body billingsvc.AdminSettlementEvidenceRequest
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	result, err := endpoints.CreditOpsUseCases.SettleUncertainOrder(r.Context(), actor.Actor(), id, body)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminRefundUncertainBillingOrder 管理员人工退款待核对账单。
func (endpoints Endpoints) AdminRefundUncertainBillingOrder(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
		return
	}
	var body billingsvc.AdminRefundUncertainRequest
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	result, err := endpoints.CreditOpsUseCases.RefundUncertainOrder(r.Context(), actor.Actor(), id, body)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminRestoreRefundedBillingOrder 管理员对已退款账单显式恢复补扣或免除（仅管理员，写流水与审计）。
func (endpoints Endpoints) AdminRestoreRefundedBillingOrder(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
		return
	}
	var body billingsvc.AdminSettlementEvidenceRequest
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	result, err := endpoints.CreditOpsUseCases.RestoreRefundedOrder(r.Context(), actor.Actor(), id, body)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// AdminBatchReviewBillingOrders 管理端批量核查/结算/退款；每项独立事务，局部失败按项返回。
func (endpoints Endpoints) AdminBatchReviewBillingOrders(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
		return
	}
	var body billingsvc.AdminBillingBatchReviewRequest
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		return
	}
	result, err := endpoints.CreditOpsUseCases.BatchReviewOrders(r.Context(), actor.Actor(), body)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}
