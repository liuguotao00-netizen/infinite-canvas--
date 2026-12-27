package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	payment "mfncanvas/internal/modules/payment/service/gateway"
	kernel "mfncanvas/internal/platform/kernel"
)

// AdminSyncPaymentOrderContext 同步单笔订单：查单使用请求/worker ctx + 超时。
func (svc Service) AdminSyncPaymentOrderContext(ctx context.Context, orderID string) (paymentdto.PaymentOrder, error) {
	store := svc.store
	order, ok, err := paymentrepository.NewStore(store).GetPaymentOrderByID(strings.TrimSpace(orderID))
	if err != nil {
		return paymentdto.PaymentOrder{}, err
	}
	if !ok {
		return paymentdto.PaymentOrder{}, paymentUserError(paymentSafe("订单不存在"))
	}
	if order.Status == paymentdto.PaymentOrderStatusCredited ||
		order.Status == paymentdto.PaymentOrderStatusClosed ||
		order.Status == paymentdto.PaymentOrderStatusPaidAnomaly {
		order.NotifyRaw = ""
		order.CheckoutValue = ""
		return order, nil
	}
	// 先记录本轮查单时间，再进入运行时校验与上游查单：
	// 插件版本不匹配、配置不可用或提前失败等不可查询订单也参与 30 秒退避与分页轮转，
	// 避免 last_queried_at 为空长期占据队首阻塞其他订单。
	if err := paymentrepository.NewStore(store).TouchPaymentOrderQueriedAt(order.ID, paymentNowUTC()); err != nil {
		return paymentdto.PaymentOrder{}, err
	}
	provider, config, _, err := svc.paymentRuntimeForOrder(store, order)
	if err != nil {
		return paymentdto.PaymentOrder{}, paymentUserError(err)
	}
	queryCtx, cancelQuery := context.WithTimeout(ctx, paymentQueryTimeout)
	result, err := provider.QueryOrder(queryCtx, config, payment.QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	cancelQuery()
	if err != nil {
		return paymentdto.PaymentOrder{}, paymentUserError(err)
	}
	if err := validatePaidQueryResult(order, result); err != nil {
		return paymentdto.PaymentOrder{}, paymentUserError(err)
	}
	if result.Paid {
		if err := payment.FulfillPaymentOrder(store, order.MerchantOrderNo, strings.TrimSpace(result.ProviderTradeNo), "reconcile:"+order.ProviderID, paymentNotifyPaidAt(result.PaidAt)); err != nil {
			return paymentdto.PaymentOrder{}, paymentUserError(err)
		}
	} else if result.Closed {
		if err := paymentsvc.MarkPaymentOrderClosed(store, order.ID); err != nil {
			return paymentdto.PaymentOrder{}, paymentUserError(err)
		}
	}
	updated, ok, err := paymentrepository.NewStore(store).GetPaymentOrderByID(order.ID)
	if err != nil || !ok {
		return paymentdto.PaymentOrder{}, paymentUserError(paymentSafe("同步后读取订单失败"))
	}
	updated.NotifyRaw = ""
	updated.CheckoutValue = ""
	return updated, nil
}

// AdminClosePaymentOrderContext 关单：查单/关单使用请求 ctx + 超时。
func (svc Service) AdminClosePaymentOrderContext(ctx context.Context, orderID string) (paymentdto.PaymentOrder, error) {
	store := svc.store
	order, ok, err := paymentrepository.NewStore(store).GetPaymentOrderByID(strings.TrimSpace(orderID))
	if err != nil {
		return paymentdto.PaymentOrder{}, err
	}
	if !ok {
		return paymentdto.PaymentOrder{}, paymentUserError(paymentSafe("订单不存在"))
	}
	if order.Status == paymentdto.PaymentOrderStatusCredited || order.Status == paymentdto.PaymentOrderStatusPaidAnomaly {
		return paymentdto.PaymentOrder{}, paymentUserError(paymentSafe("已支付订单不可关闭"))
	}
	if order.Status == paymentdto.PaymentOrderStatusClosed {
		order.NotifyRaw = ""
		order.CheckoutValue = ""
		return order, nil
	}
	opCtx, cancelOp := context.WithTimeout(ctx, paymentBackgroundTimeout)
	defer cancelOp()
	if err := svc.closePaymentOrder(store, opCtx, &order); err != nil {
		return paymentdto.PaymentOrder{}, paymentUserError(err)
	}
	updated, ok, err := paymentrepository.NewStore(store).GetPaymentOrderByID(order.ID)
	if err != nil || !ok {
		return paymentdto.PaymentOrder{}, paymentUserError(paymentSafe("关单后读取订单失败"))
	}
	updated.NotifyRaw = ""
	updated.CheckoutValue = ""
	return updated, nil
}

func (svc Service) closePaymentOrder(store *gorm.DB, ctx context.Context, order *paymentdto.PaymentOrder) error {
	if order == nil {
		return errors.New("订单不存在")
	}
	provider, config, _, err := svc.paymentRuntimeForOrder(store, *order)
	if err != nil {
		return err
	}
	queryNotFound := false
	result, queryErr := provider.QueryOrder(ctx, config, payment.QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	if queryErr == nil {
		if err := validatePaidQueryResult(*order, result); err != nil {
			return err
		}
		if result.Paid {
			return payment.FulfillPaymentOrder(store, order.MerchantOrderNo, strings.TrimSpace(result.ProviderTradeNo), "close-query", paymentNotifyPaidAt(result.PaidAt))
		}
		if result.Closed {
			return paymentsvc.MarkPaymentOrderClosedWithStatus(store, order.ID, result.ProviderStatus)
		}
	} else if errors.Is(queryErr, payment.ErrOrderNotFound) {
		queryNotFound = true
	} else {
		return errors.New("关单前查单失败，请稍后重试")
	}
	closed, err := provider.CloseOrder(ctx, config, payment.CloseRequest{MerchantOrderNo: order.MerchantOrderNo})
	if err == nil {
		if closed.MerchantOrderNo == "" {
			closed.MerchantOrderNo = order.MerchantOrderNo
		}
		if strings.TrimSpace(closed.MerchantOrderNo) != order.MerchantOrderNo {
			return errors.New("支付凭证与订单不一致")
		}
		if err := validatePaidQueryResult(*order, closed); err != nil {
			return err
		}
		if closed.Paid {
			return payment.FulfillPaymentOrder(store, order.MerchantOrderNo, strings.TrimSpace(closed.ProviderTradeNo), "close-result", paymentNotifyPaidAt(closed.PaidAt))
		}
		return paymentsvc.MarkPaymentOrderClosedWithStatus(store, order.ID, kernel.FirstNonBlankRaw(closed.ProviderStatus, "CLOSED"))
	}
	recheck, recheckErr := provider.QueryOrder(ctx, config, payment.QueryRequest{MerchantOrderNo: order.MerchantOrderNo})
	if recheckErr == nil {
		if err := validatePaidQueryResult(*order, recheck); err != nil {
			return err
		}
		if recheck.Paid {
			return payment.FulfillPaymentOrder(store, order.MerchantOrderNo, strings.TrimSpace(recheck.ProviderTradeNo), "close-recheck", paymentNotifyPaidAt(recheck.PaidAt))
		}
		if recheck.Closed {
			return paymentsvc.MarkPaymentOrderClosedWithStatus(store, order.ID, recheck.ProviderStatus)
		}
	}
	if queryNotFound && errors.Is(err, payment.ErrOrderNotFound) && errors.Is(recheckErr, payment.ErrOrderNotFound) {
		return paymentsvc.MarkPaymentOrderClosedWithStatus(store, order.ID, "NOT_FOUND")
	}
	return errors.New("支付渠道关单失败，请稍后重试")
}

func (svc Service) reconcileExpiredPaymentOrders(store *gorm.DB, ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	claims, err := paymentrepository.NewStore(store).WithContext(ctx).ClaimExpiredPaymentOrders(32)
	if err != nil {
		return
	}
	for i := range claims {
		if ctx.Err() != nil {
			return
		}
		claim := &claims[i]
		opCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		err := svc.closePaymentOrder(store, opCtx, &claim.Order)
		cancel()
		if err == nil {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		// 失败恢复携带认领代次与原状态：create_failed 不误转 pending，迟到/被接管的恢复按 fencing 忽略。
		restored, restoreErr := paymentrepository.NewStore(store).RestoreExpiredPaymentOrder(*claim, paymentsvc.TruncatePaymentError(err))
		if restoreErr != nil {
			slog.Warn(fmt.Sprintf("restore expired payment order failed: order=%s err=%v", claim.Order.ID, restoreErr))
		} else if !restored {
			slog.Warn(fmt.Sprintf("restore expired payment order skipped: order=%s claim superseded", claim.Order.ID))
		}
	}
}

// AdminPaymentReconciliationDetail 分页返回对账批次明细与真实总数（COUNT(*)）。
func (svc Service) AdminPaymentReconciliationDetail(runID, result string, page, pageSize int) (paymentsvc.PaymentReconcileRunView, []paymentsvc.PaymentReconcileItemView, int64, int, int, error) {
	store := svc.store
	runID = strings.TrimSpace(runID)
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	run, err := paymentrepository.NewStore(store).GetPaymentReconciliationRun(runID)
	if err != nil {
		return paymentsvc.PaymentReconcileRunView{}, nil, 0, page, pageSize, err
	}
	if run == nil {
		return paymentsvc.PaymentReconcileRunView{}, nil, 0, page, pageSize, paymentUserError(paymentSafe("对账记录不存在"))
	}
	if strings.TrimSpace(run.Kind) != "trade_bill" {
		return paymentsvc.PaymentReconcileRunView{}, nil, 0, page, pageSize, paymentUserError(paymentSafe("对账记录不存在"))
	}
	items, total, err := paymentrepository.NewStore(store).ListPaymentReconciliationItemsFiltered(runID, result, page, pageSize)
	if err != nil {
		return paymentsvc.PaymentReconcileRunView{}, nil, 0, page, pageSize, err
	}
	orderIDs := make([]string, 0, len(items))
	for _, item := range items {
		if id := strings.TrimSpace(item.PaymentOrderID); id != "" {
			orderIDs = append(orderIDs, id)
		}
	}
	orders, _ := paymentrepository.NewStore(store).MapPaymentOrdersByIDs(orderIDs)
	views := make([]paymentsvc.PaymentReconcileItemView, 0, len(items))
	for _, item := range items {
		view := paymentsvc.PaymentReconcileItemView{
			ID: item.ID, RunID: item.RunID, ProviderID: item.ProviderID,
			PaymentOrderID: item.PaymentOrderID, MerchantOrderNo: item.MerchantOrderNo,
			ProviderTradeNo: item.ProviderTradeNo, AmountFen: item.AmountFen, Currency: item.Currency,
			Result: item.Result, Detail: item.Detail, CreatedAt: item.CreatedAt,
		}
		if order, ok := orders[item.PaymentOrderID]; ok {
			if view.ProviderTradeNo == "" {
				view.ProviderTradeNo = order.ProviderTradeNo
			}
			if view.AmountFen == 0 {
				view.AmountFen = order.ChargeAmountFen
				if view.AmountFen == 0 {
					view.AmountFen = order.AmountFen
				}
			}
			if view.Currency == "" {
				view.Currency = order.ChargeCurrency
				if view.Currency == "" {
					view.Currency = order.Currency
				}
			}
		}
		views = append(views, view)
	}
	return paymentsvc.MarshalPaymentReconciliationRun(*run), views, total, page, pageSize, nil
}

// AdminSyncPendingPaymentOrdersContext 批量同步待支付订单，逐单继承请求/worker ctx 与超时。
// 按 last_queried_at 30 秒节流并覆盖 created/pending/create_failed 三种待定状态，防止订单饥饿与重复轮询风暴。
func (svc Service) AdminSyncPendingPaymentOrdersContext(ctx context.Context, limit int) (paymentsvc.PaymentSyncPendingResult, error) {
	store := svc.store
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	queriedBefore := time.Now().UTC().Add(-30 * time.Second).Format(time.RFC3339)
	orders, err := paymentrepository.NewStore(store).ListPaymentOrdersNeedingQuery(queriedBefore, limit)
	if err != nil {
		return paymentsvc.PaymentSyncPendingResult{}, err
	}
	result := paymentsvc.PaymentSyncPendingResult{Failed: []paymentsvc.PaymentSyncPendingFailure{}}
	for _, order := range orders {
		if ctx.Err() != nil {
			break
		}
		before := order.Status
		opCtx, cancelOp := context.WithTimeout(ctx, paymentBackgroundTimeout)
		next, syncErr := svc.AdminSyncPaymentOrderContext(opCtx, order.ID)
		cancelOp()
		if syncErr != nil {
			result.Failed = append(result.Failed, paymentsvc.PaymentSyncPendingFailure{ID: order.ID, Message: syncErr.Error()})
			continue
		}
		result.Synced++
		switch {
		case next.Status == paymentdto.PaymentOrderStatusCredited && before != paymentdto.PaymentOrderStatusCredited:
			result.Paid++
		case next.Status == paymentdto.PaymentOrderStatusClosed && before != paymentdto.PaymentOrderStatusClosed:
			result.Closed++
		}
	}
	result.Scanned = len(orders)
	result.FailedCount = len(result.Failed)
	return result, nil
}
