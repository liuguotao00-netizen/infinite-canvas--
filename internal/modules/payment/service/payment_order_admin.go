package service

import (
	gorm "gorm.io/gorm"

	paymentdto "mfncanvas/internal/modules/payment/dto"

	"strings"
)

func MarkPaymentOrderClosed(store *gorm.DB, orderID string) error {
	return MarkPaymentOrderClosedWithStatus(store, orderID, "CLOSED")
}

// PaymentReconcileRunView 对账批次视图。
type PaymentReconcileRunView struct {
	ID             string `json:"id"`
	ProviderID     string `json:"providerId"`
	ConfigID       string `json:"configId"`
	BillDate       string `json:"billDate"`
	Kind           string `json:"kind"`
	Status         string `json:"status"`
	MatchItems     int    `json:"matchItems"`
	RecoveredItems int    `json:"recoveredItems"`
	ErrorItems     int    `json:"errorItems"`
	Scanned        int    `json:"scanned"`
	Error          string `json:"error"`
	StartedAt      string `json:"startedAt"`
	CompletedAt    string `json:"completedAt"`
	CreatedAt      string `json:"createdAt"`
}

// PaymentReconcileItemView 对账明细视图。
type PaymentReconcileItemView struct {
	ID              string `json:"id"`
	RunID           string `json:"runId"`
	ProviderID      string `json:"providerId"`
	PaymentOrderID  string `json:"paymentOrderId"`
	MerchantOrderNo string `json:"merchantOrderNo"`
	Result          string `json:"result"`
	Detail          string `json:"detail"`
	CreatedAt       string `json:"createdAt"`
	ProviderTradeNo string `json:"providerTradeNo"`
	AmountFen       int64  `json:"amountFen"`
	Currency        string `json:"currency"`
}

// PaymentSyncPendingFailure 单笔同步失败项。
type PaymentSyncPendingFailure struct {
	ID      string `json:"id"`
	Message string `json:"message"`
}

// PaymentSyncPendingResult 待支付订单批量同步结果。
type PaymentSyncPendingResult struct {
	Scanned     int                         `json:"scanned"`
	Synced      int                         `json:"synced"`
	Paid        int                         `json:"paid"`
	Closed      int                         `json:"closed"`
	Failed      []PaymentSyncPendingFailure `json:"failed"`
	FailedCount int                         `json:"failedCount"`
}

func MarshalPaymentReconciliationRun(row paymentdto.PaymentReconciliationRun) PaymentReconcileRunView {
	return PaymentReconcileRunView{
		ID: row.ID, ProviderID: row.ProviderID, ConfigID: row.ConfigID, BillDate: row.BillDate,
		Kind: row.Kind, Status: row.Status,
		MatchItems: row.MatchItems, RecoveredItems: row.RecoveredItems, ErrorItems: row.Failed,
		Scanned: row.Scanned, Error: strings.TrimSpace(row.Error),
		StartedAt: row.StartedAt, CompletedAt: row.CompletedAt, CreatedAt: row.CreatedAt,
	}
}
