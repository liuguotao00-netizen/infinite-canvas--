package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// BillingAutoRefundCursor 自动退款扫描游标（RFC3339 created_at + id）。
type BillingAutoRefundCursor struct {
	CreatedAt string
	ID        string
}

var unifiedTaskFailedStatuses = []string{"failed", "cancelled"}

const billingReviewReservedFailedSQL = `billing_orders.task_id <> '' AND (
	EXISTS (SELECT 1 FROM tasks WHERE tasks.id = billing_orders.task_id AND tasks.status IN ?)
)`

// billingOrderLinkedFailedTask 账单已关联且统一任务已失败/取消。
func billingOrderLinkedFailedTask(db *gorm.DB) *gorm.DB {
	return db.Where(
		`billing_orders.task_id <> '' AND (
			EXISTS (SELECT 1 FROM tasks WHERE tasks.id = billing_orders.task_id AND tasks.status IN ?)
		)`,
		unifiedTaskFailedStatuses,
	)
}

func autoRefundableBillingQuery(db *gorm.DB) *gorm.DB {
	staleRunning := time.Now().UTC().Add(-40 * time.Minute).Format(time.RFC3339)
	q := billingOrderLinkedFailedTask(db.Model(&model.BillingOrder{}))
	return q.Where("(billing_orders.team_id = '' OR billing_orders.team_id IS NULL)").
		Where(
			`billing_orders.status IN ? OR (billing_orders.status = ? AND billing_orders.updated_at < ?)`,
			[]string{model.BillingStatusUncertain, model.BillingStatusReserved},
			model.BillingStatusRunning,
			staleRunning,
		).
		Where(billingOrderWithoutDeliveredEvidenceSQL)
}

// AutoRefundableBillingOrders 仅返回可安全自动退款的账单定位字段。
func AutoRefundableBillingOrders(limit int, before *BillingAutoRefundCursor) ([]BillingAutoRefundCursor, error) {
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	query := autoRefundableBillingQuery(db)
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

// 已有作品 URL 视为交付证据，不自动退回（含失败但已落成片）。
const billingOrderWithoutDeliveredEvidenceSQL = `NOT (
	EXISTS (SELECT 1 FROM tasks t WHERE t.id = billing_orders.task_id AND (
		LOWER(COALESCE(t.result_json, '')) LIKE '%"url"%' OR
		LOWER(COALESCE(t.result_json, '')) LIKE '%"image_url"%' OR
		LOWER(COALESCE(t.result_json, '')) LIKE '%"audio_url"%' OR
		LOWER(COALESCE(t.result_json, '')) LIKE '%"video_url"%'
	))
)`

// AutoRefundBillingOrder 事务内重新校验后退款并写核对备注。
func AutoRefundBillingOrder(id, note string) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, errors.New("账单 ID 不能为空")
	}
	note = strings.TrimSpace(note)
	if note == "" {
		note = billingAutoRefundNoteDefault
	}
	db, err := DB()
	if err != nil {
		return false, err
	}
	refunded := false
	err = db.Transaction(func(tx *gorm.DB) error {
		var candidate model.BillingOrder
		if err := tx.Select("id", "task_id").Where("id = ?", id).First(&candidate).Error; err != nil {
			return err
		}
		if taskID := strings.TrimSpace(candidate.TaskID); taskID != "" {
			lock := clause.Locking{Strength: "UPDATE"}
			var task model.Task
			if err := tx.Clauses(lock).Select("id").Where("id = ?", taskID).First(&task).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		var count int64
		if err := autoRefundableBillingQuery(tx).Where("billing_orders.id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return nil
		}
		order, err := LockBillingOrder(tx, id)
		if err != nil {
			return err
		}
		if order.Status == model.BillingStatusRefunded {
			return nil
		}
		if order.Status == model.BillingStatusSettled {
			return errors.New("已结算账单不能自动退回")
		}
		entry := model.CreditLedgerEntry{
			Type: model.CreditLedgerRefund, Note: note,
			UserID: order.UserID, Pool: order.Pool, Model: order.ModelKey, Scene: order.Scene,
		}
		hold := HoldFromOrder(order)
		account, err := releasePoolHoldInTx(tx, hold)
		if err != nil {
			return err
		}
		now := time.Now().UTC().Format(time.RFC3339)
		releaseMicro := order.ReservedAmountMicrocredits
		order.RefundedAmountMicrocredits = releaseMicro
		order.Note = note
		order.UpdatedAt = now
		updates := billingOrderRefundUpdates(order, note, now)
		updates["resolved_by"] = ""
		updates["resolution_note"] = note
		if err := updateBillingOrderState(tx, order, updates); err != nil {
			return err
		}
		entry.BillingOrderID = order.ID
		if entry.AccountID == "" {
			entry.AccountID = order.BillingAccountID
		}
		model.FillCreditLedger(&entry, account, releaseMicro, -releaseMicro)
		if entry.ID == "" {
			entry.ID = "credit-" + uuid.NewString()
		}
		if entry.CreatedAt == "" {
			entry.CreatedAt = now
		}
		if err := tx.Create(&entry).Error; err != nil {
			return err
		}
		refunded = true
		return nil
	})
	return refunded, err
}
