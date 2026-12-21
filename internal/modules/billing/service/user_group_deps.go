package service

import (
	"gorm.io/gorm"

	billingrepository "mfncanvas/internal/modules/billing/repository"
)

// CountMembershipProductsByGroup 返回引用指定用户组的启用的会员商品数量，供 users 模块删除用户组前校验。
func CountMembershipProductsByGroup(store *gorm.DB, groupCode string) (int64, error) {
	return billingrepository.NewStore(store).CountMembershipProductsByGroup(groupCode)
}
