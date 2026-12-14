package repository

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"
)

// ReserveBillingOrder 影策式预授权：池子 + 订单 + reserve 账本同一事务。
func ReserveBillingOrder(order *model.BillingOrder) (*model.BillingOrder, error) {
	if order == nil {
		return nil, errors.New("billing order required")
	}
	note := "预授权 " + strings.TrimSpace(order.ModelKey)
	ledger := model.CreditLedgerEntry{
		UserID: order.UserID, AccountID: strings.TrimSpace(order.BillingAccountID),
		Type: model.CreditLedgerReserve, Pool: order.Pool,
		Model: order.ModelKey, Scene: order.Scene, Note: note,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	return ReserveBillingAtomic(order, ledger)
}