package service

import (
	gorm "gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
)

func EnsureSignupBonus(store *gorm.DB, userID string) error {
	policy, err := loadCreditPolicy(store)
	if err != nil {
		return err
	}
	if policy.SignupBonusMicrocredits <= 0 {
		return nil
	}
	_, _, err = billingrepository.NewStore(store).GrantCreditsOnce(userID, billingdto.CreditLedgerSignupBonus, policy.SignupBonusMicrocredits, "signup:"+userID, "注册赠送算力")
	return err
}

// CheckinCreditsResult 签到结果。
type CheckinCreditsResult struct {
	Granted           bool                           `json:"granted"`
	Account           billingdto.CreditAccountPublic `json:"account"`
	BonusMicrocredits int64                          `json:"bonusMicrocredits"`
}

func PublicCreditRewards(store *gorm.DB, userID string) (WalletPolicy, error) {
	return BuildWalletPolicy(store, userID)
}
