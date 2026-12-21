package bootstrap

import (
	billingsvc "mfncanvas/internal/modules/billing/service"

	"gorm.io/gorm"
)

// billingBindings 汇总 billing 模块公开函数需要的跨域回调（均以显式参数传入，不提供隐藏的 Operations 入口）。
type billingBindings struct {
	Store         *gorm.DB
	FailedTaskIDs func(*gorm.DB, bool) *gorm.DB
	Refund        func(*gorm.DB, string, string) error
	Settle        func(*gorm.DB, string, string) error
	LookupUserID  func(string) (string, bool, error)
	Querier       billingsvc.TaskExecutorQuerier
	TaskSnapshots billingsvc.TaskSnapshotReader
}
