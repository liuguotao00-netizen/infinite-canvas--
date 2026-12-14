package repository

import (
	"strings"
	"time"

	"mfncanvas/internal/model"
	"gorm.io/gorm"
)

func paymentReferenceKey(providerID, merchantOrderNo string) string {
	return "payment:" + strings.TrimSpace(providerID) + ":" + strings.TrimSpace(merchantOrderNo)
}

func membershipBonusReferenceKey(providerID, merchantOrderNo string) string {
	return paymentReferenceKey(providerID, merchantOrderNo) + ":membership_bonus"
}

// ActiveMembershipFromPaymentOrders 以已入账支付订单的会员窗口为权益真相。
func ActiveMembershipFromPaymentOrders(userID string, now time.Time) (groupCode, endsAt string, ok bool) {
	db, err := DB()
	if err != nil {
		return "", "", false
	}
	nowStr := now.UTC().Format(time.RFC3339)
	var order model.PaymentOrder
	err = db.Where(
		"user_id = ? AND status = ? AND product_kind = ? AND membership_group <> '' AND membership_starts_at <> '' AND membership_ends_at > ? AND membership_starts_at <= ?",
		userID, model.PaymentOrderStatusCredited, model.ProductKindMembership, nowStr, nowStr,
	).Order("membership_ends_at desc").First(&order).Error
	if err != nil {
		return "", "", false
	}
	return order.MembershipGroup, order.MembershipEndsAt, true
}

func latestMembershipChainEndTx(tx *gorm.DB, userID, excludeOrderID string, paidAt time.Time) (time.Time, error) {
	var orders []model.PaymentOrder
	q := tx.Where(
		"user_id = ? AND status = ? AND product_kind = ? AND membership_ends_at <> '' AND id <> ?",
		userID, model.PaymentOrderStatusCredited, model.ProductKindMembership, excludeOrderID,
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

func CountMembershipProductsByGroup(groupCode string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.Model(&model.TopupProduct{}).Where("kind = ? AND membership_group = ? AND enabled = ?", model.TopupProductKindMembership, groupCode, true).Count(&n).Error
	return n, err
}

func CountActiveMembershipPaymentOrdersByGroup(groupCode string, now time.Time) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	nowStr := now.UTC().Format(time.RFC3339)
	var n int64
	err = db.Model(&model.PaymentOrder{}).Where(
		"status = ? AND product_kind = ? AND membership_group = ? AND membership_ends_at > ?",
		model.PaymentOrderStatusCredited, model.ProductKindMembership, groupCode, nowStr,
	).Count(&n).Error
	return n, err
}

func ListMembershipPeriodsFromPaymentOrders(userID string, limit int) ([]model.MembershipPeriod, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 20
	}
	var orders []model.PaymentOrder
	err = db.Where("user_id = ? AND status = ? AND product_kind = ? AND membership_ends_at <> ''",
		userID, model.PaymentOrderStatusCredited, model.ProductKindMembership).
		Order("membership_ends_at desc").Limit(limit).Find(&orders).Error
	if err != nil {
		return nil, err
	}
	items := make([]model.MembershipPeriod, 0, len(orders))
	for _, order := range orders {
		items = append(items, model.MembershipPeriod{
			ID: order.ID, UserID: order.UserID, GroupCode: order.MembershipGroup,
			StartsAt: order.MembershipStartsAt, EndsAt: order.MembershipEndsAt,
			Source: "payment", OrderID: order.ID, CreatedAt: order.CreatedAt,
		})
	}
	return items, nil
}

func CountProductInventorySold(productID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.Model(&model.PaymentOrder{}).Where("product_id = ? AND stock_reserved = ?", productID, true).Where(
		"status IN ?",
		[]model.PaymentOrderStatus{
			model.PaymentOrderStatusCreated,
			model.PaymentOrderStatusPending,
			model.PaymentOrderStatusClosing,
			model.PaymentOrderStatusCreateFailed,
			model.PaymentOrderStatusCredited,
		},
	).Count(&n).Error
	return n, err
}