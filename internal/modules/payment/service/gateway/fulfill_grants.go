package payment

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	billingservice "mfncanvas/internal/modules/billing/service"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	storage "mfncanvas/internal/modules/storage"
	usersservice "mfncanvas/internal/modules/users/service"
)

func grantMembershipFromPaymentTx(tx *gorm.DB, order *paymentdto.PaymentOrder, creditsMicro int64, paidAt string) (string, string, error) {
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
	// 先锁定用户行再计算当前有效会员链尾，杜绝同用户并发两笔会员支付回调导致续期窗口重叠。
	if err := usersservice.LockUserTx(tx, order.UserID); err != nil {
		return "", "", err
	}
	starts, err := paymentrepository.LatestMembershipChainEndTx(tx, order.UserID, order.ID, now)
	if err != nil {
		return "", "", err
	}
	ends := starts.Add(time.Duration(days) * 24 * time.Hour)
	startsAt := starts.Format(time.RFC3339)
	endsAt := ends.Format(time.RFC3339)
	if err := tx.Model(&paymentmodel.PaymentOrder{}).Where("id = ?", order.ID).Updates(map[string]any{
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
	if err := usersservice.ApplyMembership(tx, order.UserID, endsAt, updatedAt); err != nil {
		return "", "", err
	}
	if creditsMicro > 0 {
		note := strings.TrimSpace(order.ProductName)
		if note == "" {
			note = "会员赠送算力"
		}
		ref := paymentrepository.MembershipBonusReferenceKey(order.ProviderID, order.MerchantOrderNo)
		if err := billingservice.GrantMembershipBonus(tx, order.UserID, creditsMicro, ref, note, order.ID); err != nil {
			return "", "", err
		}
	}
	return startsAt, endsAt, nil
}

func grantStorageFromPaymentTx(tx *gorm.DB, userID string, bytes int64, days int, order *paymentdto.PaymentOrder) error {
	if bytes <= 0 || order == nil {
		return nil
	}
	return storage.GrantPurchasedCapacity(tx, storage.CapacityPurchase{
		UserID: userID, Bytes: bytes, Days: days, OrderID: order.ID, ProductID: order.ProductID, ProductName: order.ProductName,
		Reference: paymentrepository.PaymentReferenceKey(order.ProviderID, order.MerchantOrderNo),
	})
}

func grantCreditsTopupFromPaymentTx(tx *gorm.DB, order *paymentdto.PaymentOrder, micro int64) error {
	if micro <= 0 || order == nil {
		return nil
	}
	ref := paymentrepository.PaymentReferenceKey(order.ProviderID, order.MerchantOrderNo)
	return billingservice.GrantPaymentTopup(tx, order.UserID, micro, ref, order.ProductName, order.ID)
}

func assertProviderTradeNoAvailableTx(tx *gorm.DB, tradeNo, orderID string) error {
	rows, err := paymentrepository.LockPaymentOrdersByTradeNo(tx, tradeNo, orderID)
	if err != nil {
		return err
	}
	if len(rows) > 0 {
		return errors.New("渠道流水号冲突")
	}
	return nil
}
