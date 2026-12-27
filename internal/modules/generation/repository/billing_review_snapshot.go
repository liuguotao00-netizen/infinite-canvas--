package repository

import (
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	generationmodel "mfncanvas/internal/modules/generation/model"
	"mfncanvas/internal/shared/taskreview"
)

const billingReviewSnapshotLimit = 200

const billingReviewSnapshotColumns = "id, user_id, status, provider_request_id, settlement_evidence_json, billing_order_id, execution_kind, updated_at"

// GetBillingReviewSnapshot 按任务 ID 读取核对投影，不加锁；任务不存在返回 (nil, nil)。
func GetBillingReviewSnapshot(tx *gorm.DB, taskID string) (*taskreview.Snapshot, error) {
	return loadBillingReviewSnapshot(tx, taskID, false)
}

// LockBillingReviewSnapshot 在事务内按任务 ID 加锁读取核对投影；任务不存在返回 (nil, nil)。
func LockBillingReviewSnapshot(tx *gorm.DB, taskID string) (*taskreview.Snapshot, error) {
	return loadBillingReviewSnapshot(tx, taskID, true)
}

func loadBillingReviewSnapshot(tx *gorm.DB, taskID string, lock bool) (*taskreview.Snapshot, error) {
	taskID = strings.TrimSpace(taskID)
	if tx == nil || taskID == "" {
		return nil, nil
	}
	query := tx.Model(&generationmodel.Task{}).Select(billingReviewSnapshotColumns).Where("id = ?", taskID)
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var row taskreview.Snapshot
	err := query.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// LoadBillingReviewSnapshots 按给定任务 ID 批量读取核对投影；超过上限直接失败，禁止全表加载。
func LoadBillingReviewSnapshots(tx *gorm.DB, taskIDs []string) (map[string]taskreview.Snapshot, error) {
	out := map[string]taskreview.Snapshot{}
	ids := make([]string, 0, len(taskIDs))
	seen := map[string]struct{}{}
	for _, raw := range taskIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if tx == nil || len(ids) == 0 {
		return out, nil
	}
	if len(ids) > billingReviewSnapshotLimit {
		return nil, errors.New("任务核对投影批量超过上限")
	}
	var rows []taskreview.Snapshot
	if err := tx.Model(&generationmodel.Task{}).
		Select(billingReviewSnapshotColumns).
		Where("id IN ?", ids).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row
	}
	return out, nil
}
