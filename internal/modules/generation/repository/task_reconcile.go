package repository

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// BillingReconcileCursor 是任务已终态但账单仍冻结的扫描游标（(created_at,id) 升序）。
type BillingReconcileCursor struct {
	CreatedAt time.Time
	ID        string
}

// ListBillingReconcileCandidates 查询任务已终态但账单仍冻结的记录，按 (created_at,id) 游标分页。
// openOrderIDs 必须是 billing 表所有者提供的 reserved/running 账单 ID 子查询，禁止本仓储直读 billing_orders。
func (store *Store) ListBillingReconcileCandidates(openOrderIDs *gorm.DB, before *BillingReconcileCursor, limit int) ([]generationdto.Task, error) {
	if openOrderIDs == nil {
		return nil, errors.New("任务对账缺少账单只读投影")
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	db := store.DB()
	query := db.Model(&generationmodel.Task{}).
		Where("status IN ?", []string{string(taskstate.TaskStatusSucceeded), string(taskstate.TaskStatusFailed), string(taskstate.TaskStatusCancelled)}).
		Where("billing_order_id <> ''").
		Where("(provider_cancel_status IS NULL OR provider_cancel_status <> ?)", taskstate.ProviderCancelStatusRequested).
		Where("billing_order_id IN (?)", openOrderIDs)
	if before != nil && strings.TrimSpace(before.ID) != "" {
		query = query.Where("(created_at > ? OR (created_at = ? AND id > ?))", before.CreatedAt, before.CreatedAt, before.ID)
	}
	var rows []generationmodel.Task
	err := query.Order("created_at asc, id asc").Limit(limit).Find(&rows).Error
	return tasksToDTO(rows), err
}

// LockTaskForBillingReconcile 在事务内锁定任务并写入短租约，防止并发对账重复处理同一任务。
func (store *Store) LockTaskForBillingReconcile(tx *gorm.DB, taskID, owner string) (*generationdto.Task, error) {
	var task generationmodel.Task
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&task, "id = ?", strings.TrimSpace(taskID)).Error; err != nil {
		return nil, err
	}
	if task.Status != taskstate.TaskStatusSucceeded && task.Status != taskstate.TaskStatusFailed && task.Status != taskstate.TaskStatusCancelled {
		return nil, nil
	}
	// 上游取消待确认期间由 provider-cancellation worker 独占收敛，对账不得抢先转待核对。
	if task.ProviderCancelStatus == taskstate.ProviderCancelStatusRequested {
		return nil, nil
	}
	now := time.Now()
	if task.LeaseOwner != "" && task.LeaseOwner != owner && task.LeaseExpiresAt != nil && task.LeaseExpiresAt.After(now) {
		return nil, nil
	}
	result := tx.Model(&generationmodel.Task{}).Where("id = ? AND status = ?", task.ID, task.Status).Updates(map[string]any{
		"lease_owner": owner, "lease_expires_at": now.Add(time.Minute), "updated_at": now,
	})
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected != 1 {
		return nil, nil
	}
	task.LeaseOwner = owner
	expires := now.Add(time.Minute)
	task.LeaseExpiresAt = &expires
	out := generationdto.Task(task)
	return &out, nil
}

// ReleaseBillingReconcileLease 清理解析租约（仅当租约仍属于 owner）。
func (store *Store) ReleaseBillingReconcileLease(tx *gorm.DB, taskID, owner string) error {
	return tx.Model(&generationmodel.Task{}).
		Where("id = ? AND lease_owner = ?", taskID, owner).
		Updates(map[string]any{"lease_owner": "", "lease_expires_at": nil, "updated_at": time.Now()}).Error
}
