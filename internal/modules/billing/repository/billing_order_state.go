package repository

import (
	"errors"
	"strings"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"

	"gorm.io/gorm"
)

// updateBillingOrderState 以 CAS 入口更新附加字段（不改变状态时使用 order.Status 作为期望状态）。
func updateBillingOrderState(tx *gorm.DB, order *billingdto.BillingOrder, updates map[string]any) error {
	if order == nil {
		return ErrBillingStateConflict
	}
	target := order.Status
	if v, ok := updates["status"].(string); ok && v != "" {
		target = v
	}
	if err := TransitionBillingOrderTx(tx, order.ID, order.Status, target, updates); err != nil {
		return err
	}
	order.Status = target
	return nil
}

// MarkBillingUncertainAtomic 把 reserved/running 账单通过 CAS 置为 uncertain 并写入错误说明。
// 已是 uncertain 时幂等返回 nil；已结算/已退款返回状态冲突，避免覆盖终态。
func (store *Store) MarkBillingUncertainAtomic(orderID, errorText string) error {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return nil
	}
	db := store.DB()
	updates := map[string]any{
		"error_text": errorText,
		"note":       errorText,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}
	var lastErr error
	for _, expected := range []string{billingdto.BillingStatusReserved, billingdto.BillingStatusRunning} {
		err := TransitionBillingOrderTx(db, orderID, expected, billingdto.BillingStatusUncertain, updates)
		if err == nil {
			return nil
		}
		if errors.Is(err, ErrBillingStateConflict) {
			lastErr = err
			continue
		}
		return err
	}
	order, err := GetBillingOrderInTx(db, orderID)
	if err != nil {
		return err
	}
	if order == nil {
		return ErrBillingStateConflict
	}
	if order.Status == billingdto.BillingStatusUncertain {
		return nil
	}
	if lastErr != nil {
		return lastErr
	}
	return ErrBillingStateConflict
}

// UpdateBillingOrderResolutionInTx 在调用方事务内记录人工核对人/依据（不改账单状态）。
func UpdateBillingOrderResolutionInTx(tx *gorm.DB, orderID, actorUserID, note string) error {
	return tx.Model(&billingdto.BillingOrder{}).Where("id = ?", strings.TrimSpace(orderID)).Updates(map[string]any{
		"resolved_by": actorUserID, "resolution_note": note, "updated_at": time.Now().UTC().Format(time.RFC3339),
	}).Error
}

func (store *Store) RecordBillingResolution(orderID, actorUserID, note string) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		order, err := LockBillingOrder(tx, orderID)
		if err != nil {
			return err
		}
		return updateBillingOrderState(tx, order, map[string]any{
			"resolved_by":     actorUserID,
			"resolution_note": note,
			"updated_at":      time.Now().UTC().Format(time.RFC3339),
		})
	})
}
