package application

import (
	"gorm.io/gorm"

	billingsvc "mfncanvas/internal/modules/billing/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/shared/taskreview"
)

// billingTaskSnapshots 把 generation 公开核对投影适配为 billing 审阅端口，仅用于本包集成测试。
type billingTaskSnapshots struct{}

func testBillingTaskSnapshots() billingsvc.TaskSnapshotReader { return billingTaskSnapshots{} }

func (billingTaskSnapshots) Get(tx *gorm.DB, taskID string) (*taskreview.Snapshot, error) {
	return generationsvc.GetBillingReviewSnapshot(tx, taskID)
}

func (billingTaskSnapshots) Lock(tx *gorm.DB, taskID string) (*taskreview.Snapshot, error) {
	return generationsvc.LockBillingReviewSnapshot(tx, taskID)
}

func (billingTaskSnapshots) Load(tx *gorm.DB, taskIDs []string) (map[string]taskreview.Snapshot, error) {
	return generationsvc.LoadBillingReviewSnapshots(tx, taskIDs)
}
