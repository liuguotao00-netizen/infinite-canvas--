package payment

import (
	billingservice "mfncanvas/internal/modules/billing/service"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	usersservice "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"

	"errors"
	"log/slog"

	"mfncanvas/internal/shared/paymentrules"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// FulfillResult 描述一次支付履约的明确结果：
// 区分实际完成权益发放/已入账（Credited=true）与仅幂等登记异常未发放权益（Credited=false + AnomalyReason），
// 供日对账等调用方精确判定，绝不将异常登记误报为补发成功。
type FulfillResult struct {
	Credited      bool
	AnomalyReason string
}

// FulfillPaymentOrder 在单个事务内锁定订单、校验幂等与冻结商品快照，并按商品类型发放权益后标记已入账。
// 如需区分真实入账与异常登记结果，请调用 FulfillPaymentOrderResult。
func FulfillPaymentOrder(store *gorm.DB, merchantOrderNo, tradeNo, notifyRaw, paidAt string) error {
	_, err := FulfillPaymentOrderResult(store, merchantOrderNo, tradeNo, notifyRaw, paidAt)
	return err
}

// FulfillPaymentOrderResult 在单个事务内锁定订单、校验幂等与冻结商品快照，并按商品类型发放权益后标记已入账。
// 业务规则归属支付领域服务；repository 只提供行级查询与权益发放原语。
// 已关闭订单收到真实支付，或已付款会员订单目标用户组已被删除时，均不发放权益，
// 而是在同一事务幂等登记 payment_anomalies 供财务人工处理且不丢单，并返回 Credited=false 与对应 AnomalyReason。
func FulfillPaymentOrderResult(store *gorm.DB, merchantOrderNo, tradeNo, notifyRaw, paidAt string) (FulfillResult, error) {
	tradeNo = strings.TrimSpace(tradeNo)
	if tradeNo == "" {
		return FulfillResult{}, errors.New("缺少渠道流水号，拒绝履约")
	}
	if strings.TrimSpace(paidAt) == "" {
		paidAt = time.Now().UTC().Format(time.RFC3339)
	}
	order, ok, err := paymentrepository.NewStore(store).GetPaymentOrderByMerchantOrderNo(merchantOrderNo)
	if err != nil || !ok {
		return FulfillResult{}, errors.New("订单不存在")
	}
	// 已入账或已收敛支付异常订单直接幂等返回，避免重复通知重复发放权益或重复查单死循环。
	if order.Status == paymentdto.PaymentOrderStatusCredited {
		existing := strings.TrimSpace(order.ProviderTradeNo)
		if existing != "" && existing != tradeNo {
			return FulfillResult{}, errors.New("支付凭据冲突")
		}
		return FulfillResult{Credited: true}, nil
	}
	if order.Status == paymentdto.PaymentOrderStatusPaidAnomaly {
		existing := strings.TrimSpace(order.ProviderTradeNo)
		if existing != "" && existing != tradeNo {
			return FulfillResult{}, errors.New("支付凭据冲突")
		}
		return FulfillResult{Credited: false, AnomalyReason: paymentdto.PaymentAnomalyKindMembershipGroupMissing}, nil
	}
	db := store
	anomalyKind := ""
	if err := db.Transaction(func(tx *gorm.DB) error {
		return fulfillPaymentOrderTx(tx, order, merchantOrderNo, tradeNo, notifyRaw, paidAt, &anomalyKind)
	}); err != nil {
		return FulfillResult{}, err
	}
	switch anomalyKind {
	case paymentdto.PaymentAnomalyKindClosedOrderPaid:
		slog.Warn("closed payment order received paid trade, anomaly recorded", "merchantOrderNo", merchantOrderNo, "tradeNo", tradeNo)
		return FulfillResult{Credited: false, AnomalyReason: anomalyKind}, nil
	case paymentdto.PaymentAnomalyKindMembershipGroupMissing:
		slog.Warn("paid membership order target user group missing, anomaly recorded", "merchantOrderNo", merchantOrderNo, "tradeNo", tradeNo, "membershipGroup", order.MembershipGroup)
		return FulfillResult{Credited: false, AnomalyReason: anomalyKind}, nil
	}
	return FulfillResult{Credited: true}, nil
}

// fulfillPaymentOrderTx 按统一锁顺序完成支付履约：
// 用户行 → 算力账户（积分/会员赠送商品）→ 支付订单（含渠道流水冲突复核）→ 发放权益并 CAS 入账。
// 预读订单只用于确定锁对象，事务内锁定订单后仍重新校验状态、快照与流水号，禁止先锁订单再反向等用户/算力账户锁。
func fulfillPaymentOrderTx(tx *gorm.DB, preorder paymentdto.PaymentOrder, merchantOrderNo, tradeNo, notifyRaw, paidAt string, anomalyKind *string) error {
	if strings.TrimSpace(preorder.UserID) != "" && preorder.Status != paymentdto.PaymentOrderStatusClosed {
		if err := usersservice.LockUserTx(tx, preorder.UserID); err != nil {
			return err
		}
		if paymentFulfillmentUsesCreditAccount(preorder) {
			if err := billingservice.LockPersonalCreditAccountInTx(tx, preorder.UserID); err != nil {
				return err
			}
		}
	}
	var lockedRow paymentmodel.PaymentOrder
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("merchant_order_no = ?", merchantOrderNo).First(&lockedRow).Error; err != nil {
		return err
	}
	locked := paymentdto.PaymentOrder(lockedRow)
	// 行锁内再次检查终态，处理并发通知竞态。
	if locked.Status == paymentdto.PaymentOrderStatusCredited {
		existing := strings.TrimSpace(locked.ProviderTradeNo)
		if existing != "" && existing != tradeNo {
			return errors.New("支付凭据冲突")
		}
		return nil
	}
	if locked.Status == paymentdto.PaymentOrderStatusPaidAnomaly {
		existing := strings.TrimSpace(locked.ProviderTradeNo)
		if existing != "" && existing != tradeNo {
			return errors.New("支付凭据冲突")
		}
		if anomalyKind != nil {
			*anomalyKind = paymentdto.PaymentAnomalyKindMembershipGroupMissing
		}
		return nil
	}
	if locked.Status == paymentdto.PaymentOrderStatusClosed {
		if err := recordClosedPaidAnomalyTx(tx, &locked, tradeNo, paidAt); err != nil {
			return err
		}
		if anomalyKind != nil {
			*anomalyKind = paymentdto.PaymentAnomalyKindClosedOrderPaid
		}
		return nil
	}
	if existing := strings.TrimSpace(locked.ProviderTradeNo); existing != "" && existing != tradeNo {
		return errors.New("支付凭据冲突")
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
	// 预读与锁内商品类型一致；若预读缺失但锁内需要算力账户，在订单锁后不再反向获取已不可行，
	// 因此必须保证进入事务前已按预读订单锁定对应算力账户。
	if paymentFulfillmentUsesCreditAccount(locked) && !paymentFulfillmentUsesCreditAccount(preorder) {
		return errors.New("支付订单商品信息已变化，请重试")
	}
	kind := strings.TrimSpace(locked.ProductKind)
	// 已付款会员订单严格按订单冻结快照（MembershipDays/MembershipGroup/CreditsMicrocredits）直接履约，
	// 不再比对可变商品表的 updated_at；仅校验目标用户组仍在数据库中存在，若已被删则原子登记异常待人工处理。
	if kind == paymentdto.ProductKindMembership {
		groupCode := strings.TrimSpace(locked.MembershipGroup)
		exists, err := usersservice.UserGroupExists(tx, groupCode)
		if err != nil {
			return err
		}
		if !exists {
			if err := recordMembershipGroupMissingAnomalyTx(tx, &locked, tradeNo, notifyRaw, paidAt); err != nil {
				return err
			}
			if anomalyKind != nil {
				*anomalyKind = paymentdto.PaymentAnomalyKindMembershipGroupMissing
			}
			return nil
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
	res := tx.Model(&paymentmodel.PaymentOrder{}).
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

// paymentFulfillmentUsesCreditAccount 判断商品履约是否会在订单之后更新算力账户；
// 这类商品必须在事务内先于支付订单锁定账号与算力账户，避免与建单预占/停用形成锁反转。
func paymentFulfillmentUsesCreditAccount(order paymentdto.PaymentOrder) bool {
	switch strings.TrimSpace(order.ProductKind) {
	case paymentdto.ProductKindCredits, paymentdto.ProductKindMembership:
		return true
	default:
		return false
	}
}

// recordClosedPaidAnomalyTx 在已关闭订单收到真实支付时幂等登记支付异常并更新订单追踪字段。
func recordClosedPaidAnomalyTx(tx *gorm.DB, order *paymentdto.PaymentOrder, tradeNo string, paidAt string) error {
	detail := "本地订单已关闭但渠道确认已支付（渠道流水 " + tradeNo + "），需人工核对处理"
	return recordPaymentAnomalyTx(tx, order, paymentdto.PaymentAnomalyKindClosedOrderPaid, tradeNo, "", paidAt, detail, nil)
}

// recordMembershipGroupMissingAnomalyTx 在已付款会员订单的目标用户组已被删除时，
// 同一事务幂等写入 payment_anomalies 供财务人工处理，并将订单推进为 paid_anomaly 已收敛终态
// （记录 provider_trade_no、paid_at、notify_raw，清 stock_reserved 确认消费预留库存），彻底终止查单与过期关单死循环。
func recordMembershipGroupMissingAnomalyTx(tx *gorm.DB, order *paymentdto.PaymentOrder, tradeNo, notifyRaw, paidAt string) error {
	groupCode := ""
	if order != nil {
		groupCode = strings.TrimSpace(order.MembershipGroup)
	}
	detail := "已支付会员订单目标用户组(" + groupCode + ")不存在，无法自动履约（渠道流水 " + tradeNo + "），已登记支付异常待财务人工处理"
	return recordPaymentAnomalyTx(tx, order, paymentdto.PaymentAnomalyKindMembershipGroupMissing, tradeNo, notifyRaw, paidAt, detail, map[string]any{
		"status":         paymentdto.PaymentOrderStatusPaidAnomaly,
		"stock_reserved": false,
	})
}

func recordPaymentAnomalyTx(tx *gorm.DB, order *paymentdto.PaymentOrder, kind, tradeNo, notifyRaw, paidAt, detail string, extraUpdates map[string]any) error {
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
	anomaly := &paymentdto.PaymentAnomaly{
		ID:              kernel.PrefixedID("pan"),
		ProviderID:      order.ProviderID,
		ConfigID:        order.ProviderConfigID,
		OrderID:         order.MerchantOrderNo,
		Kind:            kind,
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
	if strings.TrimSpace(notifyRaw) != "" {
		updates["notify_raw"] = notifyRaw
	}
	if strings.TrimSpace(order.ProviderTradeNo) == "" {
		updates["provider_trade_no"] = tradeNo
	}
	for k, v := range extraUpdates {
		updates[k] = v
	}
	return tx.Model(&paymentmodel.PaymentOrder{}).Where("id = ?", order.ID).Updates(updates).Error
}
