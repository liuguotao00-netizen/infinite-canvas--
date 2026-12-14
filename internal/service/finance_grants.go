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

func CheckinCredits(user model.AuthUser) (map[string]any, error) {
	if user.ID == "" {
		return nil, errors.New("请先登录")
	}
	policy, err := repository.GetCreditPolicy()
	if err != nil {
		return nil, err
	}
	if policy.CheckinBonusMicrocredits <= 0 {
		return nil, errors.New("当前未开启签到奖励")
	}
	day := time.Now().UTC().Format("2006-01-02")
	account, granted, err := repository.GrantCreditsOnce(user.ID, model.CreditLedgerCheckinBonus, policy.CheckinBonusMicrocredits, "checkin:"+user.ID+":"+day, "每日签到奖励")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"granted":           granted,
		"account":           repository.CreditAccountPublic(account),
		"bonusMicrocredits": policy.CheckinBonusMicrocredits,
	}, nil
}

func PublicCreditRewards(userID string) (map[string]any, error) {
	policy, err := walletPolicy(userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"signupBonusMicrocredits":  policy.SignupBonusMicrocredits,
		"checkinBonusMicrocredits": policy.CheckinBonusMicrocredits,
		"checkedInToday":           policy.CheckedInToday,
	}, nil
}
