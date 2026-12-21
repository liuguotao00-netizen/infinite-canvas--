package service

import (
	"errors"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	"time"

	gorm "gorm.io/gorm"
)

func CheckinCredits(store *gorm.DB, userID string) (CheckinCreditsResult, error) {
	if userID == "" {
		return CheckinCreditsResult{}, errors.New("请先登录")
	}
	policy, err := loadCreditPolicy(store)
	if err != nil {
		return CheckinCreditsResult{}, err
	}
	if policy.CheckinBonusMicrocredits <= 0 {
		return CheckinCreditsResult{}, errors.New("当前未开启签到奖励")
	}
	day := time.Now().UTC().Format("2006-01-02")
	account, granted, err := billingrepository.NewStore(store).GrantCreditsOnce(userID, billingdto.CreditLedgerCheckinBonus, policy.CheckinBonusMicrocredits, "checkin:"+userID+":"+day, "每日签到奖励")
	if err != nil {
		return CheckinCreditsResult{}, err
	}
	return CheckinCreditsResult{
		Granted:           granted,
		Account:           billingrepository.CreditAccountPublic(account),
		BonusMicrocredits: policy.CheckinBonusMicrocredits,
	}, nil
}
