package application

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	usersservice "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
)

// paymentOrderDeadlineCheck 指定恢复/刷新阶段需要复核的期限边界。
type paymentOrderDeadlineCheck int

const (
	// paymentOrderCheckExpiresAt 只复核订单固化的 ExpiresAt；刷新收银台时旧 CheckoutExpiresAt 允许过期。
	paymentOrderCheckExpiresAt paymentOrderDeadlineCheck = iota
	// paymentOrderCheckEffective 同时复核 ExpiresAt 与更短的 CheckoutExpiresAt；幂等重放不得返回已过期收银台。
	paymentOrderCheckEffective
)

// paymentOrderExpiresAt 解析订单固化的 ExpiresAt。
func paymentOrderExpiresAt(order paymentdto.PaymentOrder) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(order.ExpiresAt))
	if err != nil {
		return time.Time{}, paymentSafe("订单有效期无效")
	}
	return parsed.UTC(), nil
}

// paymentOrderEffectiveDeadline 返回订单期限与较短 CheckoutExpiresAt 中更早的截止时间。
func paymentOrderEffectiveDeadline(order paymentdto.PaymentOrder) (time.Time, error) {
	deadline, err := paymentOrderExpiresAt(order)
	if err != nil {
		return time.Time{}, err
	}
	raw := strings.TrimSpace(order.CheckoutExpiresAt)
	if raw == "" {
		return deadline, nil
	}
	checkoutAt, parseErr := time.Parse(time.RFC3339, raw)
	if parseErr != nil {
		return time.Time{}, paymentSafe("收银台有效期无效")
	}
	if checkoutAt.UTC().Before(deadline) {
		return checkoutAt.UTC(), nil
	}
	return deadline, nil
}

// paymentCheckoutDeadline 计算本次收银台期限（不晚于订单固化期限），并复核调用渠道前后的到期边界：
// 订单期限或本次收银台期限任一已过期都拒绝落库，刷新绝不延长订单 ExpiresAt。
func paymentCheckoutDeadline(orderExpiresAt, checkoutExpiresAt, now time.Time) (time.Time, error) {
	deadline := orderExpiresAt.UTC()
	if !checkoutExpiresAt.IsZero() && checkoutExpiresAt.UTC().Before(deadline) {
		deadline = checkoutExpiresAt.UTC()
	}
	if !orderExpiresAt.UTC().After(now.UTC()) || !deadline.After(now.UTC()) {
		return time.Time{}, paymentSafe("支付收银台已过期，请重新发起支付")
	}
	return deadline, nil
}

// ensurePaymentOrderResumeQuotaTx 在用户行锁事务内复核既有 create_failed 订单恢复激活为 pending 时的五单上限：
// 新建下单入口通过 CountActiveUnpaidPaymentOrdersByUser（含 create_failed）封堵刷单；
// 恢复已有 create_failed 订单时则核对当前 created/pending/closing 数量，保证同时活跃收银台订单不超过五单。
func ensurePaymentOrderResumeQuotaTx(tx *gorm.DB, userID string, status paymentdto.PaymentOrderStatus) error {
	switch status {
	case paymentdto.PaymentOrderStatusCreated, paymentdto.PaymentOrderStatusPending, paymentdto.PaymentOrderStatusClosing:
		return nil
	}
	active, err := paymentrepository.NewStore(tx).CountActiveCheckoutPaymentOrdersByUser(userID)
	if err != nil {
		return err
	}
	if active >= maxActivePaymentOrdersPerUser {
		return kernel.Conflict("当前待支付订单过多，请先完成或等待旧订单关闭后再下单")
	}
	return nil
}

// lockPaymentOrderForResumeTx 在用户行锁事务内统一新建/恢复/刷新的状态转换、幂等与 active 计数准入：
//  1. 锁用户行，与同用户新建下单（CreatePaymentOrderWithProduct）及并发恢复请求串行；
//  2. 重读订单校验归属与状态：仅 created/create_failed/pending 可进入/保持 pending，终态幂等返回；
//  3. 复核到期边界（effective 模式同时检查较短 CheckoutExpiresAt）；
//  4. 非活跃订单（create_failed）转 pending 前复核五单上限，占名额的 active 状态不重复计数。
func lockPaymentOrderForResumeTx(tx *gorm.DB, userID, orderID string, now time.Time, mode paymentOrderDeadlineCheck) (paymentdto.PaymentOrder, error) {
	if err := usersservice.LockUserTx(tx, userID); err != nil {
		return paymentdto.PaymentOrder{}, err
	}
	order, err := paymentrepository.LockPaymentOrderByID(tx, orderID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return paymentdto.PaymentOrder{}, paymentUserError(paymentSafe("订单不存在"))
		}
		return paymentdto.PaymentOrder{}, err
	}
	if order.UserID != userID {
		return paymentdto.PaymentOrder{}, paymentUserError(paymentSafe("无权访问该订单"))
	}
	switch order.Status {
	case paymentdto.PaymentOrderStatusCredited:
		return *order, nil
	case paymentdto.PaymentOrderStatusPaidAnomaly:
		return *order, paymentUserError(paymentSafe("订单已支付但权益发放异常，请联系客服或财务人工处理"))
	case paymentdto.PaymentOrderStatusClosed:
		return *order, paymentUserError(paymentSafe("订单已关闭"))
	case paymentdto.PaymentOrderStatusCreated, paymentdto.PaymentOrderStatusPending, paymentdto.PaymentOrderStatusCreateFailed:
	default:
		return paymentdto.PaymentOrder{}, paymentUserError(paymentSafe("订单状态不可支付"))
	}
	var deadline time.Time
	var parseErr error
	if mode == paymentOrderCheckEffective {
		deadline, parseErr = paymentOrderEffectiveDeadline(*order)
	} else {
		deadline, parseErr = paymentOrderExpiresAt(*order)
	}
	if parseErr != nil {
		return paymentdto.PaymentOrder{}, paymentUserError(parseErr)
	}
	if !deadline.After(now.UTC()) {
		return paymentdto.PaymentOrder{}, paymentUserError(paymentSafe("订单已过期"))
	}
	if err := ensurePaymentOrderResumeQuotaTx(tx, userID, order.Status); err != nil {
		return paymentdto.PaymentOrder{}, err
	}
	return *order, nil
}

// activatePaymentOrderTx 在用户锁事务内统一新建与恢复的收银台落库：
// 调用渠道后再次复核状态、订单期限、本次收银台期限与五单准入，按条件更新写入 pending 与收银台字段
// （不写入 expires_at，刷新绝不延长订单期限）。并发通知/关单已推进终态时返回真实当前订单由调用方幂等处理。
func activatePaymentOrderTx(store *gorm.DB, order paymentdto.PaymentOrder, checkout payment.CheckoutResult, checkoutDeadline, now time.Time) (paymentdto.PaymentOrder, error) {
	nowUTC := now.UTC()
	checkoutExpiresAt := checkoutDeadline.UTC().Format(time.RFC3339)
	updatedAt := nowUTC.Format(time.RFC3339)
	var result paymentdto.PaymentOrder
	err := store.Transaction(func(tx *gorm.DB) error {
		current, err := lockPaymentOrderForResumeTx(tx, order.UserID, order.ID, nowUTC, paymentOrderCheckExpiresAt)
		if err != nil {
			return err
		}
		switch current.Status {
		case paymentdto.PaymentOrderStatusCredited, paymentdto.PaymentOrderStatusClosed, paymentdto.PaymentOrderStatusPaidAnomaly:
			result = current
			return nil
		case paymentdto.PaymentOrderStatusCreated, paymentdto.PaymentOrderStatusPending, paymentdto.PaymentOrderStatusCreateFailed:
		default:
			return paymentUserError(paymentSafe("订单状态不可支付"))
		}
		orderExpiresAt, parseErr := paymentOrderExpiresAt(current)
		if parseErr != nil {
			return paymentUserError(parseErr)
		}
		if !orderExpiresAt.After(nowUTC) || !checkoutDeadline.UTC().After(nowUTC) {
			return paymentUserError(paymentSafe("订单已过期"))
		}
		if err := ensurePaymentOrderResumeQuotaTx(tx, current.UserID, current.Status); err != nil {
			return err
		}
		updated, updateErr := paymentrepository.NewStore(tx).ActivatePaymentOrderCAS(
			current.ID,
			current.Status,
			checkout.Mode,
			checkout.Value,
			checkoutExpiresAt,
			updatedAt,
		)
		if updateErr != nil {
			return updateErr
		}
		if !updated {
			latest, ok, readErr := paymentrepository.NewStore(tx).GetPaymentOrderByID(current.ID)
			if readErr != nil {
				return readErr
			}
			if !ok {
				return paymentUserError(paymentSafe("订单不存在"))
			}
			result = latest
			return nil
		}
		current.Status = paymentdto.PaymentOrderStatusPending
		current.CheckoutMode = checkout.Mode
		current.CheckoutValue = checkout.Value
		current.CheckoutExpiresAt = checkoutExpiresAt
		current.LastError = ""
		current.UpdatedAt = updatedAt
		result = current
		return nil
	})
	return result, err
}
