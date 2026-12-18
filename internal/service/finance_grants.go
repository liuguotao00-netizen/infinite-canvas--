package service

import (
	"errors"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func EnsureSignupBonus(userID string) error {
	policy, err := repository.GetCreditPolicy()
	if err != nil {
		return err
	}
	if policy.SignupBonusMicrocredits <= 0 {
		return nil
	}
	_, _, err = repository.GrantCreditsOnce(userID, model.CreditLedgerSignupBonus, policy.SignupBonusMicrocredits, "signup:"+userID, "注册赠送算力")
	return err
}

// CheckinCreditsResult 签到结果。
type CheckinCreditsResult struct {
	Granted           bool                      `json:"granted"`
	Account           model.CreditAccountPublic `json:"account"`
	BonusMicrocredits int64                     `json:"bonusMicrocredits"`
}

func CheckinCredits(user model.AuthUser) (CheckinCreditsResult, error) {
	if user.ID == "" {
		return CheckinCreditsResult{}, errors.New("请先登录")
	}
	policy, err := repository.GetCreditPolicy()
	if err != nil {
		return CheckinCreditsResult{}, err
	}
	if policy.CheckinBonusMicrocredits <= 0 {
		return CheckinCreditsResult{}, errors.New("当前未开启签到奖励")
	}
	day := time.Now().UTC().Format("2006-01-02")
	account, granted, err := repository.GrantCreditsOnce(user.ID, model.CreditLedgerCheckinBonus, policy.CheckinBonusMicrocredits, "checkin:"+user.ID+":"+day, "每日签到奖励")
	if err != nil {
		return CheckinCreditsResult{}, err
	}
	return CheckinCreditsResult{
		Granted:           granted,
		Account:           repository.CreditAccountPublic(account),
		BonusMicrocredits: policy.CheckinBonusMicrocredits,
	}, nil
}

func PublicCreditRewards(userID string) (WalletPolicy, error) {
	return walletPolicy(userID)
}
