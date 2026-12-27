package service

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	kernel "mfncanvas/internal/platform/kernel"
	"time"

	gorm "gorm.io/gorm"
)

// CheckinCredits 每日签到发放奖励。
// 现状说明：签到「日」按 UTC 自然日切分（幂等键 checkin:<user>:<UTC 日期>），
// 因此东八区用户的新签到日从北京时间 08:00 开始；这是已知且被接受的现状，暂不按用户时区调整，避免改变幂等键语义。
func CheckinCredits(store *gorm.DB, userID string) (CheckinCreditsResult, error) {
	if userID == "" {
		return CheckinCreditsResult{}, kernel.Unauthorized("请先登录")
	}
	policy, err := loadCreditPolicy(store)
	if err != nil {
		return CheckinCreditsResult{}, err
	}
	if policy.CheckinBonusMicrocredits <= 0 {
		return CheckinCreditsResult{}, kernel.BadRequest("当前未开启签到奖励")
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
