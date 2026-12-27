package repository

import (
	"errors"
	"strings"
	"time"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"

	"gorm.io/gorm"
)

// ActiveMembershipFromPaymentOrders 以已入账支付订单的会员窗口为权益真相。
// 读取失败必须显式向上返回错误（fail-closed），禁止回落基础组导致会员权益/报价降级。
func (store *Store) ActiveMembershipFromPaymentOrders(userID string, now time.Time) (groupCode, endsAt string, ok bool, err error) {
	db := store.DB()
	nowStr := now.UTC().Format(time.RFC3339)
	var order paymentmodel.PaymentOrder
	err = db.Where(
		"user_id = ? AND status = ? AND product_kind = ? AND membership_group <> '' AND membership_starts_at <> '' AND membership_ends_at > ? AND membership_starts_at <= ?",
		userID, paymentdto.PaymentOrderStatusCredited, paymentdto.ProductKindMembership, nowStr, nowStr,
	).Order("membership_ends_at desc").First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return order.MembershipGroup, order.MembershipEndsAt, true, nil
}

// LatestMembershipChainEndTx 读取用户已入账会员订单的连续有效期末端，供履约续期计算。
func LatestMembershipChainEndTx(tx *gorm.DB, userID, excludeOrderID string, paidAt time.Time) (time.Time, error) {
	var orders []paymentmodel.PaymentOrder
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

// CountActiveMembershipPaymentOrdersByGroup 统计仍需保护目标用户组的会员支付订单数：
// 覆盖全部非 credited 会员订单（含过期/已关闭防迟到补单）以及 credited 且未到期的生效会员期。
func (store *Store) CountActiveMembershipPaymentOrdersByGroup(groupCode string, now time.Time) (int64, error) {
	db := store.DB()
	var err error
	nowStr := now.UTC().Format(time.RFC3339)
	var n int64
	err = db.Model(&paymentmodel.PaymentOrder{}).Where(
		"product_kind = ? AND membership_group = ? AND (status <> ? OR membership_ends_at > ?)",
		paymentdto.ProductKindMembership, groupCode, paymentdto.PaymentOrderStatusCredited, nowStr,
	).Count(&n).Error
	return n, err
}

// LockMembershipGroupShareTx 在创建会员订单事务内对目标 user_groups 行加 FOR SHARE 锁，
// 与管理端删除用户组的 FOR UPDATE 锁互斥，防止并发删组导致会员订单孤立。
func LockMembershipGroupShareTx(tx *gorm.DB, groupCode string) (bool, error) {
	groupCode = strings.TrimSpace(groupCode)
	if groupCode == "" {
		return false, nil
	}
	var code string
	err := tx.Raw("SELECT code FROM user_groups WHERE code = ? FOR SHARE", groupCode).Scan(&code).Error
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(code) != "", nil
}

func (store *Store) ListMembershipPeriodsFromPaymentOrders(userID string, limit int) ([]paymentdto.MembershipPeriod, error) {
	db := store.DB()
	var err error
	if limit <= 0 {
		limit = 20
	}
	var orders []paymentmodel.PaymentOrder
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
