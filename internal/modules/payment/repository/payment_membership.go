package repository

import (
	paymentdto "mfncanvas/internal/modules/payment/dto"

	"time"

	"gorm.io/gorm"
)

// ActiveMembershipFromPaymentOrders 以已入账支付订单的会员窗口为权益真相。
func (store *Store) ActiveMembershipFromPaymentOrders(userID string, now time.Time) (groupCode, endsAt string, ok bool) {
	db := store.DB()
	var err error
	nowStr := now.UTC().Format(time.RFC3339)
	var order paymentdto.PaymentOrder
	err = db.Where(
		"user_id = ? AND status = ? AND product_kind = ? AND membership_group <> '' AND membership_starts_at <> '' AND membership_ends_at > ? AND membership_starts_at <= ?",
		userID, paymentdto.PaymentOrderStatusCredited, paymentdto.ProductKindMembership, nowStr, nowStr,
	).Order("membership_ends_at desc").First(&order).Error
	if err != nil {
		return "", "", false
	}
	return order.MembershipGroup, order.MembershipEndsAt, true
}

// LatestMembershipChainEndTx 读取用户已入账会员订单的连续有效期末端，供履约续期计算。
func LatestMembershipChainEndTx(tx *gorm.DB, userID, excludeOrderID string, paidAt time.Time) (time.Time, error) {
	var orders []paymentdto.PaymentOrder
	q := tx.Where(
		"user_id = ? AND status = ? AND product_kind = ? AND membership_ends_at <> '' AND id <> ?",
		userID, paymentdto.PaymentOrderStatusCredited, paymentdto.ProductKindMembership, excludeOrderID,
	)
	if err := q.Order("membership_ends_at desc").Limit(20).Find(&orders).Error; err != nil {
		return time.Time{}, err
	}
	var latest time.Time
	for _, row := range orders {
		if row.MembershipEndsAt == "" {
			continue
		}
		end, err := time.Parse(time.RFC3339, row.MembershipEndsAt)
		if err != nil {
			continue
		}
		if end.After(latest) {
			latest = end
		}
	}
	if latest.After(paidAt) {
		return latest, nil
	}
	return paidAt.UTC(), nil
}

func (store *Store) CountActiveMembershipPaymentOrdersByGroup(groupCode string, now time.Time) (int64, error) {
	db := store.DB()
	var err error
	nowStr := now.UTC().Format(time.RFC3339)
	var n int64
	err = db.Model(&paymentdto.PaymentOrder{}).Where(
		"status = ? AND product_kind = ? AND membership_group = ? AND membership_ends_at > ?",
		paymentdto.PaymentOrderStatusCredited, paymentdto.ProductKindMembership, groupCode, nowStr,
	).Count(&n).Error
	return n, err
}

func (store *Store) ListMembershipPeriodsFromPaymentOrders(userID string, limit int) ([]paymentdto.MembershipPeriod, error) {
	db := store.DB()
	var err error
	if limit <= 0 {
		limit = 20
	}
	var orders []paymentdto.PaymentOrder
	err = db.Where("user_id = ? AND status = ? AND product_kind = ? AND membership_ends_at <> ''",
		userID, paymentdto.PaymentOrderStatusCredited, paymentdto.ProductKindMembership).
		Order("membership_ends_at desc").Limit(limit).Find(&orders).Error
	if err != nil {
		return nil, err
	}
	items := make([]paymentdto.MembershipPeriod, 0, len(orders))
	for _, order := range orders {
		items = append(items, paymentdto.MembershipPeriod{
			ID: order.ID, UserID: order.UserID, GroupCode: order.MembershipGroup,
			StartsAt: order.MembershipStartsAt, EndsAt: order.MembershipEndsAt,
			Source: "payment", OrderID: order.ID, CreatedAt: order.CreatedAt,
		})
	}
	return items, nil
}
