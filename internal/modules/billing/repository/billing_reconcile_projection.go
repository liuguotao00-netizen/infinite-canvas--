package repository

import (
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"

	"gorm.io/gorm"
)

// OpenReconcileBillingOrderIDs 返回仍处于 reserved/running 的账单 ID 子查询，供任务对账在同一连接上组合过滤。
func OpenReconcileBillingOrderIDs(db *gorm.DB) *gorm.DB {
	return db.Model(&billingmodel.BillingOrder{}).
		Select("id").
		Where("status IN ?", []string{billingdto.BillingStatusReserved, billingdto.BillingStatusRunning})
}

// ListStaleDirectTextBillingOrderIDs 扫描超时未收口的全部无任务同步直连预占单 ID
// （覆盖 agent_direct_text、voice_design、voice_clone 等所有 task_id=” 的直连调用）：
// 仅命中 task_id=”、status IN ('reserved','running') 且 updated_at <= cutoff 的记录，
// 由调用方逐条按统一锁序复核并经 CAS 收敛为 uncertain，绝不自动退款。
func ListStaleDirectTextBillingOrderIDs(db *gorm.DB, cutoff time.Time, limit int) ([]string, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	cutoffText := cutoff.UTC().Format(time.RFC3339)
	var ids []string
	err := db.Model(&billingmodel.BillingOrder{}).
		Where("task_id = ? AND status IN ? AND updated_at <= ?",
			"",
			[]string{billingdto.BillingStatusReserved, billingdto.BillingStatusRunning},
			cutoffText,
		).
		Order("updated_at asc, id asc").
		Limit(limit).
		Pluck("id", &ids).Error
	return ids, err
}
