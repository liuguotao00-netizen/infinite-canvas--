package bootstrap

import (
	"gorm.io/gorm"

	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/shared/taskreview"
)

// billingTaskSnapshots 把 generation 所有者的有界只读任务投影接入 billing 核对端口。
// 不暴露任务正文或凭据，查不到时返回 (nil, nil)，查询错误原样向上。
type billingTaskSnapshots struct{}

func (billingTaskSnapshots) Get(tx *gorm.DB, taskID string) (*taskreview.Snapshot, error) {
	return generationsvc.GetBillingReviewSnapshot(tx, taskID)
}

func (billingTaskSnapshots) Lock(tx *gorm.DB, taskID string) (*taskreview.Snapshot, error) {
	return generationsvc.LockBillingReviewSnapshot(tx, taskID)
}

func (billingTaskSnapshots) Load(tx *gorm.DB, taskIDs []string) (map[string]taskreview.Snapshot, error) {
	return generationsvc.LoadBillingReviewSnapshots(tx, taskIDs)
}
