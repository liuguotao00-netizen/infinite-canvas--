package repository

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	kernel "mfncanvas/internal/platform/kernel"

	"errors"
	"strings"
)

func (store *Store) ListUserWalletLedgerEntries(q kernel.Query) ([]billingdto.CreditLedgerEntry, int64, error) {
	accountID := strings.TrimSpace(q.AccountID)
	if accountID == "" && strings.TrimSpace(q.UserID) != "" {
		accountID = billingdto.PersonalAccountID(q.UserID)
	}
	if accountID == "" {
		return nil, 0, errors.New("wallet account required")
	}
	return store.WalletHistory(accountID, q)
}

func hydrateLedgerDisplay(entry *billingdto.CreditLedgerEntry) {
	if entry == nil {
		return
	}
	entry.Amount = billingdto.MicroToCredits(entry.AmountMicrocredits)
	entry.BalanceMicrocredits = entry.AvailableAfterMicrocredits
	entry.Balance = billingdto.MicroToCredits(entry.BalanceMicrocredits)
}

// DeleteUser 删除指定用户。
