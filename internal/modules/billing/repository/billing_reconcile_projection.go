package repository

import (
	billingdto "mfncanvas/internal/modules/billing/dto"

	"gorm.io/gorm"
)

// OpenReconcileBillingOrderIDs 返回仍处于 reserved/running 的账单 ID 子查询，供任务对账在同一连接上组合过滤。
func OpenReconcileBillingOrderIDs(db *gorm.DB) *gorm.DB {
	return db.Model(&billingdto.BillingOrder{}).
		Select("id").
		Where("status IN ?", []string{billingdto.BillingStatusReserved, billingdto.BillingStatusRunning})
}
