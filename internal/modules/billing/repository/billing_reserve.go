package repository

import (
	"errors"
	billingdto "mfncanvas/internal/modules/billing/dto"
	"strings"
	"time"
)

// ReserveBillingOrder 影策式预授权：池子 + 订单 + reserve 账本同一事务。
func (store *Store) ReserveBillingOrder(order *billingdto.BillingOrder) (*billingdto.BillingOrder, error) {
	if order == nil {
		return nil, errors.New("billing order required")
	}
	note := "预授权 " + strings.TrimSpace(order.ModelKey)
	ledger := billingdto.CreditLedgerEntry{
		UserID: order.UserID, AccountID: strings.TrimSpace(order.BillingAccountID),
		Type: billingdto.CreditLedgerReserve, Pool: order.Pool,
		Model: order.ModelKey, Scene: order.Scene, Note: note,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	return store.ReserveBillingAtomic(order, ledger)
}
