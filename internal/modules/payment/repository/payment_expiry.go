package repository

import (
	"errors"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	"time"

	"gorm.io/gorm"
)

// ClaimExpiredPaymentOrders 认领过期未支付订单为 closing。
func (store *Store) ClaimExpiredPaymentOrders(limit int) ([]paymentdto.PaymentOrder, error) {
	db := store.DB()
	if limit <= 0 || limit > 100 {
		limit = 32
	}
	nowAt := time.Now().UTC().Format(time.RFC3339)
	closingCutoff := time.Now().UTC().Add(-2 * time.Minute).Format(time.RFC3339)
	claimable := []paymentdto.PaymentOrderStatus{
		paymentdto.PaymentOrderStatusCreated, paymentdto.PaymentOrderStatusPending, paymentdto.PaymentOrderStatusCreateFailed,
	}
	var candidates []paymentdto.PaymentOrder
	if err := db.Where(
		"(status IN ? AND expires_at <> '' AND expires_at <= ?) OR (status = ? AND updated_at <= ?)",
		claimable, nowAt, paymentdto.PaymentOrderStatusClosing, closingCutoff,
	).Order("expires_at asc").Limit(limit).Find(&candidates).Error; err != nil {
		return nil, err
	}
	claimed := make([]paymentdto.PaymentOrder, 0, len(candidates))
	for _, candidate := range candidates {
		query := db.Model(&paymentdto.PaymentOrder{}).Where("id = ? AND status = ?", candidate.ID, candidate.Status)
		if candidate.Status == paymentdto.PaymentOrderStatusClosing {
			query = query.Where("updated_at = ?", candidate.UpdatedAt)
		}
		updated := query.Updates(map[string]any{
			"status": paymentdto.PaymentOrderStatusClosing, "updated_at": time.Now().UTC().Format(time.RFC3339),
		})
		if updated.Error != nil {
			return claimed, updated.Error
		}
		if updated.RowsAffected == 1 {
			candidate.Status = paymentdto.PaymentOrderStatusClosing
			claimed = append(claimed, candidate)
		}
	}
	return claimed, nil
}

func (store *Store) RestoreClosingPaymentOrder(id, message string) error {
	db := store.DB()
	return db.Model(&paymentdto.PaymentOrder{}).
		Where("id = ? AND status = ?", id, paymentdto.PaymentOrderStatusClosing).
		Updates(map[string]any{
			"status": paymentdto.PaymentOrderStatusPending, "last_error": message,
			"updated_at": time.Now().UTC().Format(time.RFC3339),
		}).Error
}

// CloseLockedPaymentOrder 在已锁定订单上把未入账单据 CAS 关闭并清除库存预留标记。
// 库存返还由支付用例在同一事务调用 billing.ReturnStock，仓储不再编排跨域服务。
func CloseLockedPaymentOrder(tx *gorm.DB, order *paymentdto.PaymentOrder, providerStatus, nowAt string) error {
	if order == nil {
		return errors.New("订单不存在")
	}
	if order.Status == paymentdto.PaymentOrderStatusCredited || order.Status == paymentdto.PaymentOrderStatusClosed {
		return nil
	}
	result := tx.Model(&paymentdto.PaymentOrder{}).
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

// ListCreditedPaymentOrdersBetween 按 (credited_at,id) 游标分页遍历区间内全部已入账订单，不再固定截断。
func (store *Store) ListCreditedPaymentOrdersBetween(providerID, startRFC3339, endRFC3339 string) ([]paymentdto.PaymentOrder, error) {
	const batchSize = 500
	db := store.DB()
	orders := make([]paymentdto.PaymentOrder, 0)
	afterCreditedAt := ""
	afterID := ""
	for {
		query := db.Where("provider_id = ? AND status = ? AND credited_at >= ? AND credited_at < ?",
			providerID, paymentdto.PaymentOrderStatusCredited, startRFC3339, endRFC3339)
		if afterCreditedAt != "" || afterID != "" {
			query = query.Where("(credited_at > ? OR (credited_at = ? AND id > ?))", afterCreditedAt, afterCreditedAt, afterID)
		}
		var batch []paymentdto.PaymentOrder
		if err := query.Order("credited_at asc, id asc").Limit(batchSize).Find(&batch).Error; err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			return orders, nil
		}
		orders = append(orders, batch...)
		if len(batch) < batchSize {
			return orders, nil
		}
		last := batch[len(batch)-1]
		afterCreditedAt = last.CreditedAt
		afterID = last.ID
	}
}

func (store *Store) FindPaymentReconciliationRunByDate(providerID, billDate string) (*paymentdto.PaymentReconciliationRun, error) {
	db := store.DB()
	var err error
	var row paymentdto.PaymentReconciliationRun
	err = db.Where("provider_id = ? AND bill_date = ? AND kind = ?", providerID, billDate, "trade_bill").
		Order("created_at desc").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (store *Store) UpdatePaymentReconciliationRun(run *paymentdto.PaymentReconciliationRun) error {
	db := store.DB()
	return db.Save(run).Error
}
