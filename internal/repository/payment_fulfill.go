package repository

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"mfncanvas/internal/model"
)

// FulfillPaymentOrder 在单个事务内锁定订单、校验幂等与商品快照，并按商品类型发放权益后标记已入账。
func FulfillPaymentOrder(merchantOrderNo, tradeNo, notifyRaw, paidAt string) error {
	if strings.TrimSpace(paidAt) == "" {
		paidAt = time.Now().UTC().Format(time.RFC3339)
	}
	order, ok, err := GetPaymentOrderByMerchantOrderNo(merchantOrderNo)
	if err != nil || !ok {
		return errors.New("订单不存在")
	}
	if order.Status == model.PaymentOrderStatusCredited {
		return nil
	}
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		return fulfillPaymentOrderTx(tx, merchantOrderNo, tradeNo, notifyRaw, paidAt)
	})
}

func fulfillPaymentOrderTx(tx *gorm.DB, merchantOrderNo, tradeNo, notifyRaw, paidAt string) error {
	var locked model.PaymentOrder
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("merchant_order_no = ?", merchantOrderNo).First(&locked).Error; err != nil {
		return err
	}
	if locked.Status == model.PaymentOrderStatusCredited {
		if trade := strings.TrimSpace(tradeNo); trade != "" {
			existing := strings.TrimSpace(locked.ProviderTradeNo)
			if existing != "" && existing != trade {
				return errors.New("支付凭据冲突")
			}
		}
		return nil
	}
	if locked.Status == model.PaymentOrderStatusClosed {
		return nil
	}
	if err := ValidatePaymentFulfillOrder(&locked); err != nil {
		return err
	}
	if trade := strings.TrimSpace(tradeNo); trade != "" {
		var duplicate int64
		if err := tx.Model(&model.PaymentOrder{}).
			Where("provider_trade_no = ? AND id <> ?", trade, locked.ID).
			Count(&duplicate).Error; err != nil {
			return err
		}
		if duplicate > 0 {
			return errors.New("渠道流水号冲突")
		}
	}
	kind := locked.ProductKind
	if kind == "" {
		kind = model.ProductKindCredits
	}
	if kind == model.ProductKindMembership {
		var product model.TopupProduct
		if err := tx.Where("id = ?", locked.ProductID).First(&product).Error; err != nil {
			return err
		}
		if strings.TrimSpace(locked.ProductSnapshotAt) != "" && product.UpdatedAt != locked.ProductSnapshotAt {
			return errors.New("会员卡版本已变更，请重新下单")
		}
	}
	switch kind {
	case model.ProductKindStorage:
		if err := GrantStorageFromPaymentTx(tx, locked.UserID, locked.StorageBytes, locked.StorageDurationDays, &locked); err != nil {
			return err
		}
	case model.ProductKindMembership:
		credits := locked.CreditsMicrocredits
		if credits <= 0 {
			credits = model.CreditsToMicro(locked.Credits)
		}
		if _, _, err := GrantMembershipFromPaymentTx(tx, &locked, credits, paidAt); err != nil {
			return err
		}
	default:
		totalMicro := locked.CreditsMicrocredits
		if totalMicro <= 0 {
			totalMicro = model.CreditsToMicro(locked.Credits)
		}
		if err := GrantCreditsTopupFromPaymentTx(tx, &locked, totalMicro); err != nil {
			return err
		}
	}
	updates := map[string]any{
		"status":            model.PaymentOrderStatusCredited,
		"stock_reserved":    false,
		"provider_trade_no": tradeNo,
		"notify_raw":        notifyRaw,
		"paid_at":           paidAt,
		"credited_at":       paidAt,
		"updated_at":        paidAt,
		"last_error":        "",
	}
	if locked.MembershipStartsAt != "" {
		updates["membership_starts_at"] = locked.MembershipStartsAt
		updates["membership_ends_at"] = locked.MembershipEndsAt
		updates["membership_group"] = locked.MembershipGroup
	}
	res := tx.Model(&model.PaymentOrder{}).
		Where("id = ? AND status <> ?", locked.ID, model.PaymentOrderStatusCredited).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("支付订单状态冲突")
	}
	return nil
}
