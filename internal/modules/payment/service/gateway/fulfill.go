package payment

import (
	billingservice "mfncanvas/internal/modules/billing/service"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	kernel "mfncanvas/internal/platform/kernel"

	"errors"
	"log/slog"

	"mfncanvas/internal/shared/paymentrules"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// FulfillPaymentOrder 在单个事务内锁定订单、校验幂等与商品快照，并按商品类型发放权益后标记已入账。
// 业务规则归属支付领域服务；repository 只提供行级查询与权益发放原语。
// 已关闭订单收到真实支付时不发放权益，而是在同一事务幂等登记 payment_anomalies 供人工处理。
func FulfillPaymentOrder(store *gorm.DB, merchantOrderNo, tradeNo, notifyRaw, paidAt string) error {
	tradeNo = strings.TrimSpace(tradeNo)
	if tradeNo == "" {
		return errors.New("缺少渠道流水号，拒绝履约")
	}
	if strings.TrimSpace(paidAt) == "" {
		paidAt = time.Now().UTC().Format(time.RFC3339)
	}
	order, ok, err := paymentrepository.NewStore(store).GetPaymentOrderByMerchantOrderNo(merchantOrderNo)
	if err != nil || !ok {
		return errors.New("订单不存在")
	}
	// 已入账订单直接幂等返回，避免重复通知重复发放权益。
	if order.Status == paymentdto.PaymentOrderStatusCredited {
		existing := strings.TrimSpace(order.ProviderTradeNo)
		if existing != "" && existing != tradeNo {
			return errors.New("支付凭据冲突")
		}
		return nil
	}
	db := store
	closedPaid := false
	if err := db.Transaction(func(tx *gorm.DB) error {
		return fulfillPaymentOrderTx(tx, merchantOrderNo, tradeNo, notifyRaw, paidAt, &closedPaid)
	}); err != nil {
		return err
	}
	if closedPaid {
		slog.Warn("closed payment order received paid trade, anomaly recorded", "merchantOrderNo", merchantOrderNo, "tradeNo", tradeNo)
	}
	return nil
}

func fulfillPaymentOrderTx(tx *gorm.DB, merchantOrderNo, tradeNo, notifyRaw, paidAt string, closedPaid *bool) error {
	var locked paymentdto.PaymentOrder
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("merchant_order_no = ?", merchantOrderNo).First(&locked).Error; err != nil {
		return err
	}
	// 行锁内再次检查终态，处理并发通知竞态。
	if locked.Status == paymentdto.PaymentOrderStatusCredited {
		existing := strings.TrimSpace(locked.ProviderTradeNo)
		if existing != "" && existing != tradeNo {
			return errors.New("支付凭据冲突")
		}
		return nil
	}
	if locked.Status == paymentdto.PaymentOrderStatusClosed {
		if err := recordClosedPaidAnomalyTx(tx, &locked, tradeNo, paidAt); err != nil {
			return err
		}
		if closedPaid != nil {
			*closedPaid = true
		}
		return nil
	}
	if err := ValidateOrderSnapshot(locked); err != nil {
		return err
	}
	if err := paymentrules.ValidateFulfillOrder(paymentrules.FulfillOrder{
		ProductKind:         locked.ProductKind,
		AmountFen:           locked.AmountFen,
		ChargeAmountFen:     locked.ChargeAmountFen,
		ChargeCurrency:      locked.ChargeCurrency,
		StorageBytes:        locked.StorageBytes,
		CreditsMicrocredits: locked.CreditsMicrocredits,
		ProductSnapshotAt:   locked.ProductSnapshotAt,
	}); err != nil {
		return err
	}
	// 渠道流水号在锁内复核，避免同一笔支付凭据入账到两个订单。
	if err := assertProviderTradeNoAvailableTx(tx, tradeNo, locked.ID); err != nil {
		return err
	}
	kind := strings.TrimSpace(locked.ProductKind)
	// 会员商品需校验下单时钉住的商品快照版本仍有效。
	if kind == paymentdto.ProductKindMembership {
		if err := billingservice.CheckMembershipSnapshot(tx, locked.ProductID, locked.ProductSnapshotAt); err != nil {
			return err
		}
	}
	switch kind {
	case paymentdto.ProductKindStorage:
		if err := grantStorageFromPaymentTx(tx, locked.UserID, locked.StorageBytes, locked.StorageDurationDays, &locked); err != nil {
			return err
		}
	case paymentdto.ProductKindMembership:
		credits := paymentrules.MembershipCreditsMicrocredits(paymentrules.FulfillOrder{
			CreditsMicrocredits: locked.CreditsMicrocredits,
		})
		if _, _, err := grantMembershipFromPaymentTx(tx, &locked, credits, paidAt); err != nil {
			return err
		}
	case paymentdto.ProductKindCredits:
		if locked.CreditsMicrocredits <= 0 {
			return errors.New("订单缺少积分充值金额快照")
		}
		if err := grantCreditsTopupFromPaymentTx(tx, &locked, locked.CreditsMicrocredits); err != nil {
			return err
		}
	default:
		return errors.New("订单商品类型无效")
	}
	updates := map[string]any{
		"status":            paymentdto.PaymentOrderStatusCredited,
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
	res := tx.Model(&paymentdto.PaymentOrder{}).
		Where("id = ? AND status <> ?", locked.ID, paymentdto.PaymentOrderStatusCredited).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("支付订单状态冲突")
	}
	return nil
}

// recordClosedPaidAnomalyTx 在已关闭订单收到真实支付时幂等登记支付异常并更新订单追踪字段。
func recordClosedPaidAnomalyTx(tx *gorm.DB, order *paymentdto.PaymentOrder, tradeNo string, paidAt string) error {
	if order == nil {
		return errors.New("订单不存在")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	amountFen := order.ChargeAmountFen
	currency := strings.TrimSpace(order.ChargeCurrency)
	if amountFen <= 0 {
		amountFen = order.AmountFen
	}
	if currency == "" {
		currency = strings.TrimSpace(order.Currency)
	}
	detail := "本地订单已关闭但渠道确认已支付（渠道流水 " + tradeNo + "），需人工核对处理"
	anomaly := &paymentdto.PaymentAnomaly{
		ID:              kernel.PrefixedID("pan"),
		ProviderID:      order.ProviderID,
		ConfigID:        order.ProviderConfigID,
		OrderID:         order.MerchantOrderNo,
		Kind:            paymentdto.PaymentAnomalyKindClosedOrderPaid,
		ProviderTradeNo: tradeNo,
		AmountFen:       amountFen,
		Currency:        currency,
		Status:          paymentdto.PaymentAnomalyStatusOpen,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if _, err := paymentrepository.NewStore(tx).CreatePaymentAnomalyTx(tx, anomaly); err != nil {
		return err
	}
	updates := map[string]any{
		"last_error": detail,
		"paid_at":    paidAt,
		"updated_at": now,
	}
	if strings.TrimSpace(order.ProviderTradeNo) == "" {
		updates["provider_trade_no"] = tradeNo
	}
	return tx.Model(&paymentdto.PaymentOrder{}).Where("id = ?", order.ID).Updates(updates).Error
}
