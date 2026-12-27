package repository

import (
	"errors"
	"time"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	kernel "mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

// expiredPaymentOrderRetryBackoff 控制过期关单失败订单的退避窗口：
// 失败恢复写入 last_error 与 updated_at 后，窗口内不再占用队首，保证后续订单可被处理。
const expiredPaymentOrderRetryBackoff = 2 * time.Minute

// expiredPaymentOrderClosingLease 是 closing 状态租约：超过该时间未推进的 closing 订单可被其他 worker 接管。
const expiredPaymentOrderClosingLease = 2 * time.Minute

// ExpiredPaymentOrderClaim 是一次过期关单认领。
// PreviousStatus 保存认领前状态用于失败恢复（create_failed 不误转 pending）；
// ClaimUpdatedAt 是认领写下的 updated_at 代次，恢复时以 (id, status=closing, updated_at) 条件更新 fencing 旧执行者。
type ExpiredPaymentOrderClaim struct {
	Order          paymentdto.PaymentOrder
	PreviousStatus paymentdto.PaymentOrderStatus
	ClaimUpdatedAt string
}

// ClaimExpiredPaymentOrders 以公平队列认领过期未支付订单为 closing：
//   - 过期候选按 updated_at/expires_at 升序轮转；上次失败且仍在退避窗口内的订单暂时让出，避免固定前 N 笔饥饿；
//   - 已 closing 超过租约时间的僵死订单可被接管（原状态不可考，失败按 pending 恢复）；
//   - 条件更新 (id, status, updated_at) 防止并发 worker 重复认领。
func (store *Store) ClaimExpiredPaymentOrders(limit int) ([]ExpiredPaymentOrderClaim, error) {
	db := store.DB()
	if limit <= 0 || limit > 100 {
		limit = 32
	}
	now := time.Now().UTC()
	nowAt := now.Format(time.RFC3339)
	closingCutoff := now.Add(-expiredPaymentOrderClosingLease).Format(time.RFC3339)
	retryCutoff := now.Add(-expiredPaymentOrderRetryBackoff).Format(time.RFC3339)
	claimable := []paymentdto.PaymentOrderStatus{
		paymentdto.PaymentOrderStatusCreated, paymentdto.PaymentOrderStatusPending, paymentdto.PaymentOrderStatusCreateFailed,
	}
	var candidates []paymentmodel.PaymentOrder
	if err := db.Where(
		"(status IN ? AND expires_at <> '' AND expires_at <= ? AND (COALESCE(last_error, '') = '' OR updated_at <= ?)) OR (status = ? AND updated_at <= ?)",
		claimable, nowAt, retryCutoff, paymentdto.PaymentOrderStatusClosing, closingCutoff,
	).Order("updated_at asc, expires_at asc, id asc").Limit(limit).Find(&candidates).Error; err != nil {
		return nil, err
	}
	claimed := make([]ExpiredPaymentOrderClaim, 0, len(candidates))
	for _, candidate := range candidates {
		claimAt := time.Now().UTC().Format(time.RFC3339)
		updated := db.Model(&paymentmodel.PaymentOrder{}).
			Where("id = ? AND status = ? AND updated_at = ?", candidate.ID, candidate.Status, candidate.UpdatedAt).
			Updates(map[string]any{
				"status": paymentdto.PaymentOrderStatusClosing, "updated_at": claimAt,
			})
		if updated.Error != nil {
			return claimed, updated.Error
		}
		if updated.RowsAffected != 1 {
			continue
		}
		previous := candidate.Status
		if previous == paymentdto.PaymentOrderStatusClosing {
			// 接管僵死 closing：原状态未知，按 pending 恢复为合法待处理状态。
			previous = paymentdto.PaymentOrderStatusPending
		}
		claimedOrder := paymentdto.PaymentOrder(candidate)
		claimedOrder.Status = paymentdto.PaymentOrderStatusClosing
		claimedOrder.UpdatedAt = claimAt
		claimed = append(claimed, ExpiredPaymentOrderClaim{
			Order: claimedOrder, PreviousStatus: previous, ClaimUpdatedAt: claimAt,
		})
	}
	return claimed, nil
}

// RestoreExpiredPaymentOrder 恢复认领后关单失败的过期订单：
// 仅在当前代次仍为 (status=closing, updated_at=ClaimUpdatedAt) 时条件更新，旧执行者迟到或已被接管时不覆盖；
// 恢复为认领前状态（create_failed 不误转 pending），写入错误并刷新 updated_at 进入失败退避。
func (store *Store) RestoreExpiredPaymentOrder(claim ExpiredPaymentOrderClaim, message string) (bool, error) {
	target := claim.PreviousStatus
	switch target {
	case paymentdto.PaymentOrderStatusCreated, paymentdto.PaymentOrderStatusPending, paymentdto.PaymentOrderStatusCreateFailed:
	default:
		target = paymentdto.PaymentOrderStatusPending
	}
	nowAt := time.Now().UTC().Format(time.RFC3339)
	updated := store.DB().Model(&paymentmodel.PaymentOrder{}).
		Where("id = ? AND status = ? AND updated_at = ?", claim.Order.ID, paymentdto.PaymentOrderStatusClosing, claim.ClaimUpdatedAt).
		Updates(map[string]any{
			"status": target, "last_error": message, "updated_at": nowAt,
		})
	if updated.Error != nil {
		return false, updated.Error
	}
	return updated.RowsAffected == 1, nil
}

// CloseLockedPaymentOrder 在已锁定订单上把未入账单据 CAS 关闭并清除库存预留标记。
// 库存返还由支付用例在同一事务调用 billing.ReturnStock，仓储不再编排跨域服务。
func CloseLockedPaymentOrder(tx *gorm.DB, order *paymentdto.PaymentOrder, providerStatus, nowAt string) error {
	if order == nil {
		return errors.New("订单不存在")
	}
	if order.Status == paymentdto.PaymentOrderStatusCredited ||
		order.Status == paymentdto.PaymentOrderStatusClosed ||
		order.Status == paymentdto.PaymentOrderStatusPaidAnomaly {
		return nil
	}
	result := tx.Model(&paymentmodel.PaymentOrder{}).
		Where("id = ? AND status = ?", order.ID, order.Status).
		Updates(map[string]any{
			"status": paymentdto.PaymentOrderStatusClosed, "stock_reserved": false,
			"provider_status": providerStatus, "closed_at": nowAt, "last_error": "", "updated_at": nowAt,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("支付订单状态冲突")
	}
	order.Status = paymentdto.PaymentOrderStatusClosed
	order.StockReserved = false
	return nil
}

// ListCreditedPaymentOrdersBetween 按支付时间（paid_at，空时回落 credited_at）对齐渠道账单日，
// 并以 id 游标分页遍历区间内全部已入账订单，消除午夜跨日假阳性差异且无固定截断。
func (store *Store) ListCreditedPaymentOrdersBetween(providerID, startRFC3339, endRFC3339 string) ([]paymentdto.PaymentOrder, error) {
	const batchSize = 500
	db := store.DB()
	orders := make([]paymentdto.PaymentOrder, 0)
	afterID := ""
	for {
		query := db.Where(
			"provider_id = ? AND status = ? AND COALESCE(NULLIF(paid_at, ''), credited_at) >= ? AND COALESCE(NULLIF(paid_at, ''), credited_at) < ?",
			providerID, paymentdto.PaymentOrderStatusCredited, startRFC3339, endRFC3339,
		)
		if afterID != "" {
			query = query.Where("id > ?", afterID)
		}
		var batch []paymentmodel.PaymentOrder
		if err := query.Order("id asc").Limit(batchSize).Find(&batch).Error; err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			return orders, nil
		}
		for _, row := range batch {
			orders = append(orders, paymentdto.PaymentOrder(row))
		}
		if len(batch) < batchSize {
			return orders, nil
		}
		afterID = batch[len(batch)-1].ID
	}
}

func (store *Store) FindPaymentReconciliationRunByDate(providerID, billDate string) (*paymentdto.PaymentReconciliationRun, error) {
	db := store.DB()
	var row paymentmodel.PaymentReconciliationRun
	err := db.Where("provider_id = ? AND bill_date = ? AND kind = ?", providerID, billDate, "trade_bill").
		Order("created_at desc").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := paymentdto.PaymentReconciliationRun(row)
	return &out, nil
}

// UpdatePaymentReconciliationRun 仅在批次仍处于当前运行代次（status=running 且 started_at 匹配）时更新状态/错误；
// 旧执行者迟到或被接管后返回 409，不覆盖新的终态记录。
func (store *Store) UpdatePaymentReconciliationRun(run *paymentdto.PaymentReconciliationRun) error {
	if run == nil {
		return kernel.BadRequest("对账批次不能为空")
	}
	updated := store.DB().Model(&paymentmodel.PaymentReconciliationRun{}).
		Where("id = ? AND status = ? AND started_at = ?", run.ID, "running", run.StartedAt).
		Updates(map[string]any{
			"status": run.Status, "error": run.Error, "completed_at": run.CompletedAt,
			"scanned": run.Scanned, "paid": run.Paid, "closed": run.Closed, "failed": run.Failed,
			"match_items": run.MatchItems, "recovered_items": run.RecoveredItems,
		})
	if updated.Error != nil {
		return updated.Error
	}
	if updated.RowsAffected != 1 {
		return kernel.Conflict("对账批次已被接管或结束，旧执行结果未写入")
	}
	return nil
}
