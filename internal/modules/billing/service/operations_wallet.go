package service

import (
	billingdto "mfncanvas/internal/modules/billing/dto"

	gorm "gorm.io/gorm"

	"errors"
	billingrepository "mfncanvas/internal/modules/billing/repository"

	kernel "mfncanvas/internal/platform/kernel"
	"strings"
)

// GetUserWallet 个人钱包摘要：账户、影策式流水投影与赠送策略。
func GetUserWallet(store *gorm.DB, userID string, q kernel.Query) (WalletSummary, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return WalletSummary{}, errors.New("请先登录")
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 || q.PageSize > 100 {
		q.PageSize = 30
	}
	account, err := billingrepository.NewStore(store).GetOrCreateCreditAccount(userID)
	if err != nil {
		return WalletSummary{}, err
	}
	accountID := strings.TrimSpace(account.ID)
	if accountID == "" {
		accountID = billingdto.PersonalAccountID(userID)
	}
	entries, total, err := billingrepository.NewStore(store).WalletHistory(accountID, q)
	if err != nil {
		return WalletSummary{}, err
	}
	if entries == nil {
		entries = []billingdto.CreditLedgerEntry{}
	}
	policy, err := BuildWalletPolicy(store, userID)
	if err != nil {
		return WalletSummary{}, err
	}
	return WalletSummary{
		Account:  *account,
		Entries:  entries,
		Total:    total,
		Page:     q.Page,
		PageSize: q.PageSize,
		Policy:   policy,
	}, nil
}
