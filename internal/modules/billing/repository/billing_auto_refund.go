package repository

import (
	"errors"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	"mfncanvas/internal/platform/audit"
	"strings"
	"time"

	"gorm.io/gorm"
)

// BillingAutoRefundCursor 自动退款扫描游标（RFC3339 created_at + id）。
type BillingAutoRefundCursor struct {
	CreatedAt string
	ID        string
}

// autoRefundableBillingQuery 收敛自动退款范围：
// 仅 task 已失败/取消、无媒体恢复/交付资源/结果保存失败证据、账单仍为 reserved/running 且超过宽限期；
// 明确排除 uncertain（待人工核对）与 succeeded。
func autoRefundableBillingQuery(db *gorm.DB) *gorm.DB {
	graceCutoff := time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339)
	q := db.Model(&billingmodel.BillingOrder{}).Where("billing_orders.task_id <> ?", "")
	return q.Where("(billing_orders.team_id = '' OR billing_orders.team_id IS NULL)").
		Where("billing_orders.status IN ?", []string{billingdto.BillingStatusReserved, billingdto.BillingStatusRunning}).
		Where("billing_orders.updated_at < ?", graceCutoff)
}

// AutoRefundableBillingOrders 仅返回可安全自动退款的账单定位字段。
func (store *Store) AutoRefundableBillingOrders(failedIDs *gorm.DB, limit int, before *BillingAutoRefundCursor) ([]BillingAutoRefundCursor, error) {
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	db := store.DB()
	var err error
	query := autoRefundableBillingQuery(db).Where("billing_orders.task_id IN (?)", failedIDs)
	if before != nil && before.ID != "" {
		query = query.Where(
			"billing_orders.created_at < ? OR (billing_orders.created_at = ? AND billing_orders.id < ?)",
			before.CreatedAt, before.CreatedAt, before.ID,
		)
	}
	var items []BillingAutoRefundCursor
	err = query.Select("billing_orders.id", "billing_orders.created_at").
		Order("billing_orders.created_at desc, billing_orders.id desc").
		Limit(limit).
		Find(&items).Error
	return items, err
}

const billingAutoRefundNoteDefault = "系统自动退回：已开启冻结算力自动退回"

// AutoRefundBillingOrder 事务内重新校验后退款并写核对备注。
func (store *Store) AutoRefundBillingOrder(lockTask func(*gorm.DB, string, string) (bool, error), id, note string) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, errors.New("账单 ID 不能为空")
	}
	note = strings.TrimSpace(note)
	if note == "" {
		note = billingAutoRefundNoteDefault
	}
	db := store.DB()
	var err error
	refunded := false
	err = db.Transaction(func(tx *gorm.DB) error {
		var candidate billingmodel.BillingOrder
		if err := tx.Select("id", "task_id", "user_id").Where("id = ?", id).First(&candidate).Error; err != nil {
			return err
		}
		if candidate.TaskID == "" {
			return nil
		}
		// 统一锁序：先预锁算力账户，再锁任务行，最后锁账单行（credit_accounts → tasks → billing_orders）。
		if err := LockOrderCreditAccountInTx(tx, id); err != nil {
			return err
		}
		ok, err := lockTask(tx, candidate.TaskID, candidate.UserID)
		if err != nil || !ok {
			return err
		}
		order, err := LockBillingOrder(tx, id)
		if err != nil {
			return err
		}
		if order.TaskID != candidate.TaskID || order.UserID != candidate.UserID {
			return nil
		}
		var count int64
		if err := autoRefundableBillingQuery(tx).Where("billing_orders.id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return nil
		}
		if order.Status == billingdto.BillingStatusRefunded {
			return nil
		}
		if order.Status == billingdto.BillingStatusSettled || order.Status == billingdto.BillingStatusUncertain {
			return errors.New("仅冻结中的账单可自动退回")
		}
		entry := billingdto.CreditLedgerEntry{
			Type: billingdto.CreditLedgerRefund, Note: note,
			UserID: order.UserID, Pool: order.Pool, Model: order.ModelKey, Scene: order.Scene,
		}
		if err := store.RefundLockedOrderInTx(tx, order, note, entry); err != nil {
			return err
		}
		if err := audit.AppendAdminAudit(tx, "", "billing.auto_refund", "billing_order", order.ID, note, map[string]any{
			"orderId": order.ID, "taskId": order.TaskID, "amountMicrocredits": order.ReservedAmountMicrocredits, "status": billingdto.BillingStatusRefunded,
		}); err != nil {
			return err
		}
		refunded = true
		return nil
	})
	return refunded, err
}
