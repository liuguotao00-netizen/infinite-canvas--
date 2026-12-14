package repository

import (
	"errors"
	"time"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ClaimExpiredPaymentOrders 认领过期未支付订单为 closing。
func ClaimExpiredPaymentOrders(limit int) ([]model.PaymentOrder, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 32
	}
	nowAt := time.Now().UTC().Format(time.RFC3339)
	closingCutoff := time.Now().UTC().Add(-2 * time.Minute).Format(time.RFC3339)
	claimable := []model.PaymentOrderStatus{
		model.PaymentOrderStatusCreated, model.PaymentOrderStatusPending, model.PaymentOrderStatusCreateFailed,
	}
	var candidates []model.PaymentOrder
	if err := db.Where(
		"(status IN ? AND expires_at <> '' AND expires_at <= ?) OR (status = ? AND updated_at <= ?)",
		claimable, nowAt, model.PaymentOrderStatusClosing, closingCutoff,
	).Order("expires_at asc").Limit(limit).Find(&candidates).Error; err != nil {
		return nil, err
	}
	claimed := make([]model.PaymentOrder, 0, len(candidates))
	for _, candidate := range candidates {
		query := db.Model(&model.PaymentOrder{}).Where("id = ? AND status = ?", candidate.ID, candidate.Status)
		if candidate.Status == model.PaymentOrderStatusClosing {
			query = query.Where("updated_at = ?", candidate.UpdatedAt)
		}
		updated := query.Updates(map[string]any{
			"status": model.PaymentOrderStatusClosing, "updated_at": time.Now().UTC().Format(time.RFC3339),
		})
		if updated.Error != nil {
			return claimed, updated.Error
		}
		if updated.RowsAffected == 1 {
			candidate.Status = model.PaymentOrderStatusClosing
			claimed = append(claimed, candidate)
		}
	}
	return claimed, nil
}

func RestoreClosingPaymentOrder(id, message string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.PaymentOrder{}).
		Where("id = ? AND status = ?", id, model.PaymentOrderStatusClosing).
		Updates(map[string]any{
			"status": model.PaymentOrderStatusPending, "last_error": message,
			"updated_at": time.Now().UTC().Format(time.RFC3339),
		}).Error
}

func MarkPaymentOrderClosedWithStatus(id, providerStatus string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	nowAt := time.Now().UTC().Format(time.RFC3339)
	return db.Transaction(func(tx *gorm.DB) error {
		var order model.PaymentOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&order).Error; err != nil {
			return err
		}
		if order.Status == model.PaymentOrderStatusCredited || order.Status == model.PaymentOrderStatusClosed {
			return nil
		}
		if order.StockReserved {
			if err := tx.Model(&model.TopupProduct{}).Where("id = ?", order.ProductID).
				Updates(map[string]any{"stock_remaining": gorm.Expr("stock_remaining + 1")}).Error; err != nil {
				return err
			}
		}
		return tx.Model(&model.PaymentOrder{}).Where("id = ?", id).Updates(map[string]any{
			"status": model.PaymentOrderStatusClosed, "stock_reserved": false,
			"provider_status": providerStatus, "closed_at": nowAt, "last_error": "", "updated_at": nowAt,
		}).Error
	})
}

func ListCreditedPaymentOrdersBetween(providerID, startRFC3339, endRFC3339 string) ([]model.PaymentOrder, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var orders []model.PaymentOrder
	err = db.Where("provider_id = ? AND status = ? AND credited_at >= ? AND credited_at < ?",
		providerID, model.PaymentOrderStatusCredited, startRFC3339, endRFC3339).
		Order("credited_at asc").Find(&orders).Error
	return orders, err
}

func FindPaymentReconciliationRunByDate(providerID, billDate string) (*model.PaymentReconciliationRun, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var row model.PaymentReconciliationRun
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

func UpdatePaymentReconciliationRun(run *model.PaymentReconciliationRun) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Save(run).Error
}
