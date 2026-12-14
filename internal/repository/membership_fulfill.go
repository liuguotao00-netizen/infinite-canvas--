package repository

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/model"
)

func GrantMembershipFromPaymentTx(tx *gorm.DB, order *model.PaymentOrder, creditsMicro int64, paidAt string) (string, string, error) {
	if order == nil {
		return "", "", errors.New("payment order required")
	}
	days := order.MembershipDays
	groupCode := strings.TrimSpace(order.MembershipGroup)
	if days <= 0 || groupCode == "" {
		return "", "", nil
	}
	if strings.TrimSpace(order.MembershipEndsAt) != "" {
		return order.MembershipStartsAt, order.MembershipEndsAt, nil
	}
	now := time.Now().UTC()
	if paidAt != "" {
		if t, err := time.Parse(time.RFC3339, paidAt); err == nil {
			now = t.UTC()
		}
	}
	starts, err := latestMembershipChainEndTx(tx, order.UserID, order.ID, now)
	if err != nil {
		return "", "", err
	}
	ends := starts.Add(time.Duration(days) * 24 * time.Hour)
	startsAt := starts.Format(time.RFC3339)
	endsAt := ends.Format(time.RFC3339)
	if err := tx.Model(&model.PaymentOrder{}).Where("id = ?", order.ID).Updates(map[string]any{
		"membership_starts_at": startsAt,
		"membership_ends_at":   endsAt,
		"membership_group":     groupCode,
	}).Error; err != nil {
		return "", "", err
	}
	order.MembershipStartsAt = startsAt
	order.MembershipEndsAt = endsAt
	order.MembershipGroup = groupCode
	updatedAt := now.Format(time.RFC3339)
	if err := tx.Model(&model.User{}).Where("id = ?", order.UserID).Updates(map[string]any{
		"membership_until": endsAt,
		"user_group":       groupCode,
		"updated_at":       updatedAt,
	}).Error; err != nil {
		return "", "", err
	}
	if creditsMicro > 0 {
		note := strings.TrimSpace(order.ProductName)
		if note == "" {
			note = "会员赠送算力"
		}
		ref := membershipBonusReferenceKey(order.ProviderID, order.MerchantOrderNo)
		_, _, err := GrantCreditsOnceTx(tx, order.UserID, model.CreditLedgerMembershipBonus, creditsMicro, ref, note, order.ID)
		if err != nil {
			return "", "", err
		}
	}
	return startsAt, endsAt, nil
}