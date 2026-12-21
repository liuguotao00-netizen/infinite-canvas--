package service

import (
	gorm "gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"

	"time"
)

// WalletPolicy 用户钱包可见的赠送与签到状态（对齐影策 public credit policy）。
type WalletPolicy struct {
	SignupBonusMicrocredits  int64 `json:"signupBonusMicrocredits"`
	CheckinBonusMicrocredits int64 `json:"checkinBonusMicrocredits"`
	CheckedInToday           bool  `json:"checkedInToday"`
}

// WalletSummary GET /api/wallet 响应。
type WalletSummary struct {
	Account  billingdto.CreditAccount       `json:"account"`
	Entries  []billingdto.CreditLedgerEntry `json:"entries"`
	Total    int64                          `json:"total"`
	Page     int                            `json:"page"`
	PageSize int                            `json:"pageSize"`
	Policy   WalletPolicy                   `json:"policy"`
}

func BuildWalletPolicy(store *gorm.DB, userID string) (WalletPolicy, error) {
	policy, err := loadCreditPolicy(store)
	if err != nil {
		return WalletPolicy{}, err
	}
	day := time.Now().UTC().Format("2006-01-02")
	checked, err := billingrepository.NewStore(store).CreditReferenceExists("checkin:" + userID + ":" + day)
	if err != nil {
		return WalletPolicy{}, err
	}
	return WalletPolicy{
		SignupBonusMicrocredits:  policy.SignupBonusMicrocredits,
		CheckinBonusMicrocredits: policy.CheckinBonusMicrocredits,
		CheckedInToday:           checked,
	}, nil
}
