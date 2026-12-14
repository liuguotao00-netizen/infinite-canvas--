package service

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// WalletPolicy 用户钱包可见的赠送与签到状态（对齐影策 public credit policy）。
type WalletPolicy struct {
	SignupBonusMicrocredits  int64 `json:"signupBonusMicrocredits"`
	CheckinBonusMicrocredits int64 `json:"checkinBonusMicrocredits"`
	CheckedInToday           bool  `json:"checkedInToday"`
}

// WalletSummary GET /api/wallet 响应。
type WalletSummary struct {
	Account  model.CreditAccount       `json:"account"`
	Entries  []model.CreditLedgerEntry `json:"entries"`
	Total    int64                     `json:"total"`
	Page     int                       `json:"page"`
	PageSize int                       `json:"pageSize"`
	Policy   WalletPolicy              `json:"policy"`
}

func walletPolicy(userID string) (WalletPolicy, error) {
	policy, err := repository.GetCreditPolicy()
	if err != nil {
		return WalletPolicy{}, err
	}
	day := time.Now().UTC().Format("2006-01-02")
	checked, err := repository.CreditReferenceExists("checkin:" + userID + ":" + day)
	if err != nil {
		return WalletPolicy{}, err
	}
	return WalletPolicy{
		SignupBonusMicrocredits:  policy.SignupBonusMicrocredits,
		CheckinBonusMicrocredits: policy.CheckinBonusMicrocredits,
		CheckedInToday:           checked,
	}, nil
}

// GetUserWallet 个人钱包摘要：账户、影策式流水投影与赠送策略。
func GetUserWallet(userID string, q model.Query) (WalletSummary, error) {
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
	account, err := repository.GetOrCreateCreditAccount(userID)
	if err != nil {
		return WalletSummary{}, err
	}
	accountID := strings.TrimSpace(account.ID)
	if accountID == "" {
		accountID = model.PersonalAccountID(userID)
	}
	entries, total, err := repository.WalletHistory(accountID, q)
	if err != nil {
		return WalletSummary{}, err
	}
	if entries == nil {
		entries = []model.CreditLedgerEntry{}
	}
	policy, err := walletPolicy(userID)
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
