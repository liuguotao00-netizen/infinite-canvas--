package service

import (
	"time"

	"gorm.io/gorm"

	paymentrepository "mfncanvas/internal/modules/payment/repository"
)

// ActiveMembershipGroup 返回用户当前生效的支付订单会员组及到期时间。
// 供 users 模块通过 bootstrap 注入计算有效用户组，避免 users 反向依赖 payment；
// 数据库读取失败必须显式返回错误，禁止静默回落基础组。
func ActiveMembershipGroup(store *gorm.DB, userID string, now time.Time) (groupCode, endsAt string, ok bool, err error) {
	return paymentrepository.NewStore(store).ActiveMembershipFromPaymentOrders(userID, now)
}

// CountActiveMembershipPaymentOrdersByGroup 返回引用指定用户组的未过期会员支付订单数量。
func CountActiveMembershipPaymentOrdersByGroup(store *gorm.DB, groupCode string, now time.Time) (int64, error) {
	return paymentrepository.NewStore(store).CountActiveMembershipPaymentOrdersByGroup(groupCode, now)
}
